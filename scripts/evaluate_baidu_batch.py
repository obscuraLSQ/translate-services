#!/usr/bin/env python3
"""Replay captured KISS aggregate requests and write a Baidu text report.

The input files are intentionally parsed as a stream of JSON values because
captured files may contain line comments and more than one top-level array.
No credentials are written to the report; request/response bodies are kept so
the translated text can be compared with the original node in the report.
"""

from __future__ import annotations

import argparse
import datetime as dt
import html
import hashlib
import json
import os
import re
import time
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path
from typing import Any, Iterable


HTML_TAG = re.compile(r"<[^>]+>")
HTML_ENTITY = re.compile(r"&[a-zA-Z]+;|&#[0-9]+;")
# Match Go unicode.IsSpace, used by strings.Fields. Python str.split also
# treats U+001C..U+001F as whitespace; Go does not.
GO_SPACE = re.compile(r"[\t\n\v\f\r \u0085\u00a0\u1680\u2000-\u200a\u2028\u2029\u202f\u205f\u3000]+")


def strip_line_comments(text: str) -> str:
    """Remove // comments on their own line without touching URL/text values."""
    return "\n".join(
        " " * len(line) if re.match(r"^\s*//", line) else line for line in text.split("\n")
    )


def load_requests(path: Path) -> list[dict[str, Any]]:
    """Load every request object from one or more top-level JSON arrays."""
    return [capture["request"] for capture in load_captures(path)]


def load_captures(path: Path) -> list[dict[str, Any]]:
    decoder = json.JSONDecoder()
    raw = path.read_text(encoding="utf-8-sig")
    source = strip_line_comments(raw)
    captures = []
    position = 0
    page = 0
    while position < len(source):
        previous = position
        while position < len(source) and source[position].isspace():
            position += 1
        if position >= len(source):
            break
        value, position = decoder.raw_decode(source, position)
        page += 1
        comments = raw[previous:position].split('"texts"', 1)[0]
        urls = re.findall(r"^\s*//[^\n]*?(https?://\S+)", comments, re.MULTILINE)
        if not isinstance(value, list):
            raise ValueError(f"{path}: top-level value must be an array")
        for index, item in enumerate(value, 1):
            if (not isinstance(item, dict) or not isinstance(item.get("texts"), list)
                    or not item["texts"] or not all(isinstance(t, str) for t in item["texts"])):
                raise ValueError(f"{path}: page {page} batch {index} requires a nonempty string array texts")
            captures.append({"request": item, "page_index": page, "page_batch_index": index,
                             "source_url": urls[0] if urls else ""})
    if not captures:
        raise ValueError(f"{path}: no batches found")
    return captures


def normalize_text(text: str) -> str:
    text = HTML_TAG.sub("", text)
    text = HTML_ENTITY.sub("", text)
    return " ".join(part for part in GO_SPACE.split(text) if part)


def submitted_texts(texts: Any) -> list[str]:
    if not isinstance(texts, list):
        return []
    return [normalized for text in texts if isinstance(text, str)
            for normalized in [normalize_text(text)] if normalized]


def response_items(body: Any) -> list[Any] | None:
    if isinstance(body, list):
        items = body
    elif isinstance(body, dict) and isinstance(body.get("translations"), list):
        items = body["translations"]
    else:
        return None
    return items


def safe_json(data: bytes) -> Any:
    try:
        return json.loads(data.decode("utf-8"))
    except (UnicodeDecodeError, json.JSONDecodeError):
        return None


def analyze_response(payload: dict[str, Any], status: int | None, response_body: Any, error: str = "") -> dict[str, Any]:
    texts = payload["texts"]
    normalized = [normalize_text(text) for text in texts]
    positions = [i for i, text in enumerate(normalized) if text]
    submitted = [normalized[i] for i in positions]
    items = response_items(response_body)
    http_ok = status is not None and 200 <= status < 300
    output_count = len(items) if items is not None else None
    output_match = items is not None and len(items) == len(texts)
    valid_items = items is not None and all(isinstance(item, dict) and isinstance(item.get("text"), str) for item in items)
    nonempty = valid_items and output_match and all(items[i]["text"].strip() for i in positions)
    preserved = valid_items and output_match and all(items[i]["text"] == texts[i] for i, text in enumerate(normalized) if not text)
    returned = None
    evidence = "unavailable"
    expected_in_error = None
    if http_ok and output_match and valid_items:
        returned = len(positions)
        evidence = "validated_endpoint_response"
    elif isinstance(response_body, dict):
        details = response_body.get("details")
        if isinstance(details, str):
            match = re.search(r"expected (\d+) segments, got (\d+)", details)
            if match:
                expected_in_error, returned = map(int, match.groups())
                evidence = "explicit_count_in_error"
    count_match = returned is not None and returned == len(submitted)
    if http_ok and not (valid_items and output_match and nonempty and preserved):
        error = error or "invalid final response: node count, text fields, nonempty translations or preserved nodes"
    if not http_ok:
        error = error or f"HTTP {status}"
    joined = "\n".join(submitted)
    return {
        "error": error, "original_nodes": len(texts),
        "submitted_segments": len(submitted), "preserved_nodes": len(texts) - len(submitted),
        "normalized_texts": normalized, "submitted_positions": positions,
        "submitted_query": joined, "submitted_runes": len(joined),
        "submitted_bytes": len(joined.encode("utf-8")),
        "input_replacement_characters": sum(text.count("\ufffd") for text in texts),
        "exceeds_batch_limit": len(joined) > 2000 or len(joined.encode("utf-8")) > 6000,
        "http_returned_nodes": output_count, "output_count_match": output_match,
        "returned_segments": returned,
        "count_difference": returned - len(submitted) if returned is not None else None,
        "count_evidence": evidence, "expected_segments_in_error": expected_in_error,
        "count_match": count_match, "nonempty_translations": bool(nonempty),
        "preserved_nodes_match": bool(preserved),
        "valid_complete_batch": bool(http_ok and not error and output_match and count_match and nonempty and preserved),
    }


def request_one(url: str, token: str, payload: dict[str, Any], timeout: float) -> dict[str, Any]:
    body = json.dumps(payload, ensure_ascii=False).encode("utf-8")
    request = urllib.request.Request(
        url,
        data=body,
        method="POST",
        headers={
            "Content-Type": "application/json",
            "Accept": "application/json",
            **({"Authorization": f"Bearer {token}"} if token else {}),
        },
    )
    started = time.perf_counter()
    status: int | None = None
    status_text = ""
    response_body: Any = None
    response_raw = ""
    error = ""
    try:
        # A local replay must not accidentally traverse a configured HTTP proxy.
        opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
        with opener.open(request, timeout=timeout) as response:
            status = response.status
            status_text = response.reason or ""
            raw = response.read()
            response_raw = raw.decode("utf-8", errors="replace")
            response_body = safe_json(raw)
    except urllib.error.HTTPError as exc:
        status = exc.code
        status_text = exc.reason or ""
        raw = exc.read()
        response_raw = raw.decode("utf-8", errors="replace")
        response_body = safe_json(raw)
        error = f"HTTP {exc.code}: {status_text}"
    except (urllib.error.URLError, TimeoutError, OSError) as exc:
        error = f"request failed: {exc}"
    elapsed_ms = round((time.perf_counter() - started) * 1000, 2)

    return {
        "request": payload,
        "response": response_body,
        "response_raw": response_raw,
        "status": status,
        "status_text": status_text,
        "elapsed_ms": elapsed_ms,
        **analyze_response(payload, status, response_body, error),
    }


def iter_rows(files: Iterable[Path], url: str, token: str, timeout: float, delay: float):
    for path in files:
        try:
            captures = load_captures(path)
        except Exception as exc:
            yield {"file": str(path), "batch_index": 0, "error": f"input failed: {exc}"}
            continue
        for index, capture in enumerate(captures, 1):
            row = request_one(url, token, capture["request"], timeout)
            row.update({k: v for k, v in capture.items() if k != "request"})
            row["file"] = str(path)
            row["batch_index"] = index
            yield row
            if row["status"] in (401, 403) or row["status"] is None:
                raise RuntimeError("replay stopped after authentication/connection failure; fix the service before retrying")
            if delay:
                time.sleep(delay)


def stats(rows: list[dict[str, Any]]) -> dict[str, Any]:
    valid_rows = [row for row in rows if "original_nodes" in row]
    completed = [row for row in valid_rows if row["valid_complete_batch"]]
    errors = [row for row in valid_rows if row["error"]]
    observed = [row for row in valid_rows if row["returned_segments"] is not None]
    eligible = [row for row in valid_rows if row["submitted_segments"] > 0]
    count_matches = [row for row in eligible if row["count_match"]]
    return {
        "batches": len(valid_rows),
        "original_nodes": sum(row["original_nodes"] for row in valid_rows),
        "submitted_segments": sum(row["submitted_segments"] for row in valid_rows),
        "returned_segments": sum(row["returned_segments"] for row in observed),
        "count_difference": sum(row["count_difference"] for row in observed),
        "unknown_count_batches": len(valid_rows) - len(observed),
        "observed_count_batches": len(observed),
        "count_match_batches": len(count_matches),
        "eligible_batches": len(eligible),
        "quantity_match_rate": round(len(count_matches) / len(eligible), 4) if eligible else None,
        "observed_quantity_match_rate": round(sum(row["count_match"] for row in observed) / len(observed), 4) if observed else None,
        "valid_complete_batch_rate": round(len(completed) / len(valid_rows), 4) if valid_rows else 0,
        "error_batches": len(errors),
        "total_elapsed_ms": round(sum(row["elapsed_ms"] for row in valid_rows), 2),
        "average_elapsed_ms": round(sum(row["elapsed_ms"] for row in valid_rows) / len(valid_rows), 2) if valid_rows else 0,
        "submitted_runes": sum(row["submitted_runes"] for row in valid_rows),
        "submitted_bytes": sum(row["submitted_bytes"] for row in valid_rows),
        "input_errors": sum("original_nodes" not in row for row in rows),
        "input_replacement_characters": sum(row.get("input_replacement_characters", 0) for row in valid_rows),
        "max_nodes_per_batch": max((row["original_nodes"] for row in valid_rows), default=0),
    }


def pct(value: float | None) -> str:
    return f"{value * 100:.1f}%" if value is not None else "N/A"


def md_cell(value: Any) -> str:
    return html.escape(str(value)).replace("|", "&#124;").replace("\n", "<br>")


def count(value: int | None) -> str:
    return str(value) if value is not None else "未知"


def comparison_markdown(row: dict[str, Any]) -> list[str]:
    source = row["request"]["texts"]
    items = response_items(row.get("response"))
    if items is None or len(items) != len(source) or not all(isinstance(i, dict) for i in items):
        return ["输入与输出无法安全按位置对应，分别保留完整原文和完整响应：", "",
                "<pre>" + html.escape(json.dumps(source, ensure_ascii=False, indent=2)) + "</pre>",
                "<pre>" + html.escape(row["response_raw"]) + "</pre>"]
    lines = ["| # | 原始节点 | 清洗后提交文本 | 返回译文 |", "|---|---|---|---|"]
    for i, (original, item) in enumerate(zip(source, items)):
        normalized = row["normalized_texts"][i] or "（本地保留，不提交）"
        lines.append(f"| {i} | {md_cell(original)} | {md_cell(normalized)} | {md_cell(item.get('text'))} |")
    return lines


def markdown_report(rows: list[dict[str, Any]], url: str, generated_at: str, provider_label: str) -> str:
    groups: list[tuple[str, list[dict[str, Any]]]] = []
    for row in rows:
        key = row.get("file", "unknown")
        for group_key, group_rows in groups:
            if group_key == key:
                group_rows.append(row)
                break
        else:
            groups.append((key, [row]))

    lines = [
        f"# {provider_label} 批量测评报告",
        "",
        f"生成时间：`{generated_at}`；接口：`{url}`",
        "",
        f"本报告重放采集的 KISS Translator 请求，测评{provider_label} 链路。原始批次不重新组批；输入先按后端规则移除标签和实体、折叠空白，清洗为空的节点本地保留。",
        "",
        "计数口径：HTTP 返回节点包含本地保留节点，不能直接视为百度原始段数。成功时记录后端校验/归一化后的有效段数（单个待译节点的多个非空译文可合并），不能推知上游原始段数；失败时仅从明确的 expected/got 错误取被拒绝的段数，否则记为未知，不记为 0。未测试的其他翻译层不列入本次统计。",
        "",
        "数量匹配率 = 已证实匹配的批次 / 实际提交段数大于零的所有批次（含失败）；完整率 = 无调用错误、数量匹配、待译节点译文非空且保留节点原样返回的批次 / 所有批次。未知计数批次单列。耗时为本地 HTTP 全程（含服务处理与上游等待），字符/字节是规范化 q（含段间换行）的规模，不是百度账单。数量正确不证明语义或顺序正确。",
        "",
        f"样本边界：最多 {stats(rows)['max_nodes_per_batch']} 个节点/批次；原始数据含 {stats(rows)['input_replacement_characters']} 个 U+FFFD 替换字符，原样保留。若所有批次只有一个节点，不能据此评估多节点聚合稳定性。",
        "",
        "## 汇总",
        "",
        "| 文件 | 批次 | 原始节点 | 实际提交 | 已知返回段数 | 已知差值 | 未知批次 | 匹配率 | 有效完整率 | 错误 | 平均耗时 | 提交字符/字节 |",
        "|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|",
    ]
    for name, group in groups + [("合计", rows)]:
        summary = stats(group)
        label = "合计" if name == "合计" else Path(name).name
        lines.append(f"| {label} | {summary['batches']} | {summary['original_nodes']} | {summary['submitted_segments']} | {summary['returned_segments']} | {summary['count_difference']} | {summary['unknown_count_batches']} | {pct(summary['quantity_match_rate'])} | {pct(summary['valid_complete_batch_rate'])} | {summary['error_batches']} | {summary['average_elapsed_ms']:.2f} ms | {summary['submitted_runes']} / {summary['submitted_bytes']} |")

    lines += ["", "## 批次明细", "", "| 文件# | 原始/提交/返回 | 差值 | 匹配 | 完整 | 状态 | 耗时 | 字符/字节 |", "|---|---:|---:|---|---|---|---:|---:|"]
    for row in rows:
        if "original_nodes" not in row:
            lines.append(f"| {Path(row['file']).name}#{row['batch_index']} | - | - | - | - | {row['error']} | - | - |")
            continue
        state = f"{row['status']} {row['status_text']}".strip()
        if row["error"]:
            state += f"; {row['error']}"
        lines.append(f"| {Path(row['file']).name}#{row['batch_index']} | {row['original_nodes']}/{row['submitted_segments']}/{count(row['returned_segments'])} | {count(row['count_difference'])} | {'是' if row['count_match'] else '否/未知'} | {'是' if row['valid_complete_batch'] else '否'} | {md_cell(state)} | {row['elapsed_ms']:.2f} ms | {row['submitted_runes']}/{row['submitted_bytes']} |")

    lines += ["", "## 翻译内容对照", "", "每条保留原始请求与接口响应；当数量不一致时不强行按下标补齐。", ""]
    for row in rows:
        if "request" not in row:
            continue
        lines += [f"### {Path(row['file']).name}#{row['batch_index']}", "",
                  f"网页：{row.get('source_url', '')}；页内批次：{row.get('page_batch_index', '')}", ""]
        lines += comparison_markdown(row)
        if row["error"]:
            lines += ["", f"> 错误：`{row['error']}`"]
        lines.append("")
    return "\n".join(lines)


def html_report(report: dict[str, Any]) -> str:
    """Standalone report with source/normalized/translation comparison and raw evidence."""
    esc = lambda value: html.escape(str(value), quote=True)
    summary = report["summary"]
    metrics = [("批次", summary["batches"]), ("原始节点", summary["original_nodes"]),
               ("实际提交段数", summary["submitted_segments"]),
               ("已知返回段数", summary["returned_segments"]),
               ("已知差值", summary["count_difference"]), ("未知计数批次", summary["unknown_count_batches"]),
               ("数量匹配率", pct(summary["quantity_match_rate"])),
               ("有效完整率", pct(summary["valid_complete_batch_rate"])),
               ("调用错误批次", summary["error_batches"]),
               ("平均耗时 ms", summary["average_elapsed_ms"]),
               ("规范化 q 字符", summary["submitted_runes"]), ("UTF-8 字节", summary["submitted_bytes"])]
    parts = ['<!doctype html><html lang="zh-CN"><meta charset="utf-8">',
             '<meta name="viewport" content="width=device-width,initial-scale=1">',
             '<title>百度文本翻译测评</title><style>',
             'body{font:15px/1.6 system-ui,sans-serif;max-width:1400px;margin:auto;padding:24px;color:#172033;background:#f6f8fc}',
             'table{border-collapse:collapse;width:100%;background:white;margin:12px 0}th,td{border:1px solid #dce2ec;padding:10px;text-align:left;vertical-align:top;overflow-wrap:anywhere}',
             'th{background:#eaf0f8}td{white-space:pre-wrap}details{padding:12px;margin:12px 0;background:white;border:1px solid #dce2ec;border-radius:6px}',
             'summary{cursor:pointer;font-weight:600}.ok{color:#087443}.bad{color:#b32323}pre{white-space:pre-wrap;overflow-wrap:anywhere;background:#f1f4f9;padding:12px}',
             '.metrics{display:grid;grid-template-columns:repeat(auto-fit,minmax(160px,1fr));gap:10px}.metric{background:white;padding:12px}.metric b{display:block;font-size:22px}',
             f'</style><h1>{esc(report["provider_label"])} 测评</h1>',
             f'<p>{esc(report["generated_at"])} · {esc(report["url"])} · {esc(report["provider"])}</p>',
             '<p>本次按采集批次原样重放。成功段数为后端校验/归一化后的有效段数，单节点多段译文可合并，不能推知百度原始段数；失败段数仅取错误中的明确数量，否则记为未知。完整率检查数量、非空译文及本地保留节点，不评价语义质量。</p>',
             f'<p>最多 {summary["max_nodes_per_batch"]} 节点/批次。单节点样本不能证明多节点聚合稳定性。输入含 {summary["input_replacement_characters"]} 个 U+FFFD 替换字符，未修正文案。字符数是 q 规模，不是账单；耗时包含本地和上游等待。</p>',
             '<div class="metrics">']
    parts += [f'<div class="metric">{esc(label)}<b>{esc(value)}</b></div>' for label, value in metrics]
    parts += ['</div><h2>按文件汇总</h2><table><tr><th>文件</th><th>批次</th><th>原始/提交/已知返回</th><th>未知计数</th><th>数量匹配率</th><th>完整率</th><th>错误</th><th>平均 ms</th></tr>']
    for filename in dict.fromkeys(row["file"] for row in report["batches"]):
        group = stats([row for row in report["batches"] if row["file"] == filename])
        parts.append(f'<tr><td>{esc(filename)}</td><td>{group["batches"]}</td><td>{group["original_nodes"]}/{group["submitted_segments"]}/{group["returned_segments"]}</td><td>{group["unknown_count_batches"]}</td><td>{pct(group["quantity_match_rate"])}</td><td>{pct(group["valid_complete_batch_rate"])}</td><td>{group["error_batches"]}</td><td>{group["average_elapsed_ms"]}</td></tr>')
    parts.append('</table><h2>逐批内容与原始证据</h2>')
    for row in report["batches"]:
        if "request" not in row:
            parts.append(f'<pre>{esc(row)}</pre>')
            continue
        state = "完整" if row["valid_complete_batch"] else "失败/不完整"
        parts += [f'<details><summary class="{"ok" if row["valid_complete_batch"] else "bad"}">{esc(Path(row["file"]).name)} #{row["batch_index"]} · {state} · HTTP {esc(row["status"])} · {row["elapsed_ms"]} ms · 提交 {row["submitted_segments"]} / 返回 {count(row["returned_segments"])} · 差值 {count(row["count_difference"])}</summary>',
                  f'<p>网页：{esc(row.get("source_url", ""))} · 页组 {row.get("page_index", "")} / 页内批次 {row.get("page_batch_index", "")} · 数量依据：{esc(row["count_evidence"])}</p>']
        if row["error"]:
            parts.append(f'<p class="bad">{esc(row["error"])}</p>')
        items = response_items(row["response"])
        texts = row["request"]["texts"]
        if items is not None and len(items) == len(texts) and all(isinstance(item, dict) for item in items):
            parts.append('<table><tr><th>#</th><th style="width:32%">原始节点</th><th style="width:32%">实际提交文本</th><th style="width:32%">返回译文</th></tr>')
            for i, item in enumerate(items):
                parts.append(f'<tr><td>{i}</td><td>{esc(texts[i])}</td><td>{esc(row["normalized_texts"][i] or "（本地保留，不提交）")}</td><td>{esc(item.get("text"))}</td></tr>')
            parts.append('</table>')
        else:
            parts.append('<p>数量/格式不一致，不能安全逐节点对应。原始列表及响应分别展示在下方。</p>')
        parts += ['<details><summary>请求 JSON</summary><pre>' + esc(json.dumps(row["request"], ensure_ascii=False, indent=2)) + '</pre></details>',
                  '<details><summary>完整响应 / 错误</summary><pre>' + esc(row["response_raw"]) + '</pre></details></details>']
    return "\n".join(parts) + '</html>'


def write_reports(report: dict[str, Any], output: Path, markdown_only: bool, report_name: str) -> None:
    output.mkdir(parents=True, exist_ok=True)
    (output / f"{report_name}_report.json").write_text(json.dumps(report, ensure_ascii=False, indent=2), encoding="utf-8")
    (output / f"{report_name}_report.md").write_text(markdown_report(report["batches"], report["url"], report["generated_at"], report["provider_label"]), encoding="utf-8")
    if not markdown_only:
        (output / f"{report_name}_report.html").write_text(html_report(report), encoding="utf-8")


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("files", nargs="*", type=Path, default=[Path("1.json"), Path("2.json"), Path("3.json")])
    parser.add_argument("--url", default=os.getenv("BAIDU_BATCH_URL", "http://127.0.0.1:60024/translate/batch"))
    parser.add_argument("--token-env", default="ACCESS_TOKEN", help="environment variable containing backend access token")
    parser.add_argument("--timeout", type=float, default=30)
    parser.add_argument("--delay", type=float, default=0.05, help="delay between batches in seconds")
    parser.add_argument("--output-dir", type=Path, default=Path("reports") / "baidu-text" / dt.datetime.now().strftime("%Y%m%d-%H%M%S"))
    parser.add_argument("--provider-label", default="百度文本翻译", help="provider label shown in the report")
    parser.add_argument("--report-name", default="baidu_text_batch", help="report file basename")
    parser.add_argument("--markdown-only", action="store_true", help="skip standalone HTML generation")
    parser.add_argument("--render-json", type=Path, help="regenerate reports from saved JSON without HTTP calls")
    args = parser.parse_args()
    if args.render_json:
        write_reports(json.loads(args.render_json.read_text(encoding="utf-8")), args.output_dir, args.markdown_only, args.report_name)
        return 0
    if args.timeout <= 0 or args.delay < 0:
        parser.error("timeout must be positive and delay must be nonnegative")
    parsed_url = urllib.parse.urlsplit(args.url)
    if parsed_url.scheme != "http" or parsed_url.hostname not in ("localhost", "127.0.0.1", "::1") or parsed_url.username:
        parser.error("replay URL must be a local HTTP endpoint without credentials")
    # Validate the whole corpus before the first quota-consuming POST.
    for path in args.files:
        load_requests(path)
    args.output_dir.mkdir(parents=True, exist_ok=True)
    if (args.output_dir / "batches.jsonl").exists():
        parser.error("output directory already contains a replay; choose a new directory or use --render-json")
    rows = []
    run_error = ""
    with (args.output_dir / "batches.jsonl").open("w", encoding="utf-8") as journal:
        try:
            for row in iter_rows(args.files, args.url, os.getenv(args.token_env, ""), args.timeout, args.delay):
                rows.append(row)
                journal.write(json.dumps(row, ensure_ascii=False) + "\n")
                journal.flush()
                print(f"{row['file']}#{row['batch_index']}: HTTP {row.get('status')} {row.get('elapsed_ms', 0)} ms", flush=True)
        except RuntimeError as exc:
            run_error = str(exc)
    generated_at = dt.datetime.now(dt.timezone.utc).astimezone().isoformat(timespec="seconds")
    report = {
        "generated_at": generated_at,
        "provider": args.report_name,
        "provider_label": args.provider_label,
        "run_error": run_error,
        "source_files": [{"name": str(path), "sha256": hashlib.sha256(path.read_bytes()).hexdigest()} for path in args.files],
        "url": args.url,
        "summary": stats(rows),
        "batches": rows,
    }
    write_reports(report, args.output_dir, args.markdown_only, args.report_name)
    print(json.dumps(report["summary"], ensure_ascii=False, indent=2))
    print(f"Reports: {args.output_dir}")
    return 0 if not run_error and not any(row.get("error") for row in rows) else 2


if __name__ == "__main__":
    raise SystemExit(main())
