#!/usr/bin/env python3
"""Small deterministic checks for evaluate_baidu_batch.py."""

import importlib.util
import json
import tempfile
import threading
import unittest
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path


SCRIPT = Path(__file__).with_name("evaluate_baidu_batch.py")
SPEC = importlib.util.spec_from_file_location("evaluate_baidu_batch", SCRIPT)
MODULE = importlib.util.module_from_spec(SPEC)
assert SPEC.loader is not None
SPEC.loader.exec_module(MODULE)


class EvaluateBatchTest(unittest.TestCase):
    def test_loads_multiple_commented_arrays(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "capture.json"
            path.write_text(
                '// page one\n[{"texts":["<i1>Hello</i1>", "  "], "from":"en", "to":"zh-CN"}]\n'
                '[{"texts":["World"],"from":"en","to":"zh-CN"}]',
                encoding="utf-8",
            )
            requests = MODULE.load_requests(path)
        self.assertEqual(len(requests), 2)
        self.assertEqual(MODULE.submitted_texts(requests[0]["texts"]), ["Hello"])

    def test_summary_counts_match_and_errors(self):
        rows = [
            {"original_nodes": 2, "submitted_segments": 1, "returned_segments": 1,
             "count_difference": 0, "count_match": True, "valid_complete_batch": True,
             "error": "", "elapsed_ms": 10, "submitted_runes": 5, "submitted_bytes": 5},
            {"original_nodes": 1, "submitted_segments": 1, "returned_segments": 0,
             "count_difference": -1, "count_match": False, "valid_complete_batch": False,
             "error": "HTTP 502", "elapsed_ms": 20, "submitted_runes": 3, "submitted_bytes": 3},
        ]
        summary = MODULE.stats(rows)
        self.assertEqual(summary["batches"], 2)
        self.assertEqual(summary["original_nodes"], 3)
        self.assertEqual(summary["submitted_segments"], 2)
        self.assertEqual(summary["returned_segments"], 1)
        self.assertEqual(summary["quantity_match_rate"], 0.5)
        self.assertEqual(summary["valid_complete_batch_rate"], 0.5)
        self.assertEqual(summary["error_batches"], 1)

    def test_local_preserved_nodes_are_not_upstream_segments(self):
        payload = {"texts": ["<b>Hello</b>\nworld", " \n ", "<br>"], "from": "en", "to": "zh-CN"}
        response = [{"text": "你好世界", "src": "en"}, {"text": " \n "}, {"text": "<br>"}]
        result = MODULE.analyze_response(payload, 200, response)
        self.assertEqual(result["original_nodes"], 3)
        self.assertEqual(result["submitted_segments"], 1)
        self.assertEqual(result["http_returned_nodes"], 3)
        self.assertEqual(result["returned_segments"], 1)
        self.assertEqual(result["submitted_query"], "Hello world")
        self.assertTrue(result["valid_complete_batch"])
        response[0]["text"] = " "
        result = MODULE.analyze_response(payload, 200, response)
        self.assertTrue(result["count_match"])
        self.assertFalse(result["valid_complete_batch"])

    def test_error_counts_are_explicit_or_unknown(self):
        payload = {"texts": ["one", "two"], "to": "zh"}
        result = MODULE.analyze_response(payload, 502, {"details": "invalid batch translation result: expected 2 segments, got 3"})
        self.assertEqual(result["returned_segments"], 3)
        self.assertEqual(result["count_difference"], 1)
        self.assertFalse(result["count_match"])
        result = MODULE.analyze_response(payload, 502, {"details": "upstream timeout"})
        self.assertIsNone(result["returned_segments"])
        self.assertIsNone(result["count_difference"])
        result = MODULE.analyze_response(payload, 200, [None, {"text": "二"}])
        self.assertEqual(result["http_returned_nodes"], 2)
        self.assertIsNone(result["returned_segments"])
        self.assertFalse(result["valid_complete_batch"])

    def test_empty_preserved_batch_is_complete_but_not_a_language_sample(self):
        result = MODULE.analyze_response({"texts": [" "]}, 200, [{"text": " "}])
        self.assertTrue(result["valid_complete_batch"])
        result["elapsed_ms"] = 1
        summary = MODULE.stats([result])
        self.assertIsNone(summary["quantity_match_rate"])
        self.assertEqual(summary["valid_complete_batch_rate"], 1)

    def test_http_replay_and_reports_preserve_evidence(self):
        seen = []
        class Handler(BaseHTTPRequestHandler):
            def log_message(self, *args):
                pass

            def do_POST(self):
                payload = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
                seen.append((payload, self.headers.get("Authorization")))
                response = [{"text": "你好", "src": "en"}]
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.end_headers()
                self.wfile.write(json.dumps(response).encode())

        with HTTPServer(("127.0.0.1", 0), Handler) as server:
            thread = threading.Thread(target=server.serve_forever, daemon=True)
            thread.start()
            payload = {"texts": ["<script>alert(1)</script>"], "from": "en", "to": "zh-CN"}
            try:
                row = MODULE.request_one(f"http://127.0.0.1:{server.server_port}/translate/batch", "test-secret", payload, 2)
            finally:
                server.shutdown()
                thread.join()
        self.assertEqual(seen, [(payload, "Bearer test-secret")])
        self.assertTrue(row["valid_complete_batch"])
        self.assertGreaterEqual(row["elapsed_ms"], 0)
        row.update(file="capture.json", batch_index=1)
        report = {"batches": [row], "summary": MODULE.stats([row]), "generated_at": "test", "url": "http://localhost/translate/batch", "provider": "baidu-text", "provider_label": "百度文本翻译"}
        html_report = MODULE.html_report(report)
        self.assertNotIn("<script>alert(1)</script>", html_report)
        self.assertIn("&lt;script&gt;", html_report)
        self.assertNotIn("test-secret", json.dumps(report))
        with tempfile.TemporaryDirectory() as directory:
            MODULE.write_reports(report, Path(directory), False, "baidu_text_batch")
            self.assertTrue((Path(directory) / "baidu_text_batch_report.html").exists())
            self.assertEqual(json.loads((Path(directory) / "baidu_text_batch_report.json").read_text(encoding="utf-8"))["batches"][0]["request"], payload)

    def test_markdown_only_does_not_write_html(self):
        report = {"batches": [], "summary": MODULE.stats([]), "generated_at": "test", "url": "http://localhost/translate/batch", "provider": "baidu-llm-nmt", "provider_label": "百度大模型 NMT"}
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory)
            MODULE.write_reports(report, output, True, "baidu_llm_nmt")
            self.assertTrue((output / "baidu_llm_nmt_report.md").exists())
            self.assertFalse((output / "baidu_llm_nmt_report.html").exists())

    def test_go_whitespace_and_utf8_size(self):
        text = " a\u00a0b\u2003c\x1cd &nbsp; &#33; &#١; "
        self.assertEqual(MODULE.normalize_text(text), "a b c\x1cd &#١;")


if __name__ == "__main__":
    unittest.main()
