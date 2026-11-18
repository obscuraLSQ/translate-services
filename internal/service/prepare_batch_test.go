package service

import (
	"errors"
	"reflect"
	"testing"
)

type preparingProvider struct {
	*singleOnlyProvider
	prepare func([]string) ([]string, error)
}

func (p preparingProvider) PrepareBatch(texts []string) ([]string, error) { return p.prepare(texts) }

func TestBatchPreparationDefaultAndOriginalIsolation(t *testing.T) {
	texts := []string{"<b>one</b>\n  two &amp;", " "}
	got, err := PrepareBatch(&singleOnlyProvider{}, texts)
	if err != nil || !reflect.DeepEqual(got, texts) {
		t.Fatalf("got=%v err=%v", got, err)
	}
	got[0] = "changed"
	if texts[0] == got[0] {
		t.Fatal("default preparation aliases original input")
	}
	provider := preparingProvider{prepare: func(nodes []string) ([]string, error) {
		nodes[0] = "prepared"
		return nodes, nil
	}}
	got, err = PrepareBatch(provider, texts)
	if err != nil || got[0] != "prepared" || texts[0] == "prepared" {
		t.Fatalf("got=%v original=%v err=%v", got, texts, err)
	}
}

func TestBatchPreparationRejectsCountChangesAndPreservesErrors(t *testing.T) {
	want := errors.New("provider input limit")
	for _, test := range []struct {
		output []string
		err    error
	}{
		{nil, nil}, {[]string{"a", "b", "c"}, nil}, {nil, want},
	} {
		provider := preparingProvider{prepare: func([]string) ([]string, error) { return test.output, test.err }}
		got, err := PrepareBatch(provider, []string{"one", "two"})
		if got != nil || err == nil || (test.err != nil && !errors.Is(err, want)) {
			t.Fatalf("got=%v err=%v", got, err)
		}
	}
}
