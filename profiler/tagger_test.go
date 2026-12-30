package profiler

import (
	"context"
	"errors"
	"runtime/pprof"
	"testing"

	"github.com/wasilak/profilego/core"
)

var (
	_ core.Tagger = (*PyroscopeTagger)(nil)
	_ core.Tagger = (*PprofTagger)(nil)
)

func TestTaggers(t *testing.T) {
	t.Parallel()

	taggers := map[string]core.Tagger{
		"pyroscope": NewPyroscopeTagger(),
		"pprof":     NewPprofTagger(),
	}
	for name, tagger := range taggers {
		t.Run(name+"/AddTag", func(t *testing.T) {
			t.Parallel()
			if err := tagger.AddTag("test_key", "test_value"); err != nil {
				t.Fatalf("AddTag returned error: %v", err)
			}
		})

		t.Run(name+"/TagWrapper runs fn with ctx", func(t *testing.T) {
			t.Parallel()
			type ctxKey struct{}
			ctx := context.WithValue(t.Context(), ctxKey{}, "marker")
			executed := false
			err := tagger.TagWrapper(ctx, "test_key", "test_value", func(c context.Context) error {
				executed = true
				if c.Value(ctxKey{}) != "marker" {
					t.Error("context values must be propagated to fn")
				}
				return nil
			})
			if err != nil {
				t.Fatalf("TagWrapper returned error: %v", err)
			}
			if !executed {
				t.Fatal("function was not executed inside TagWrapper")
			}
		})

		t.Run(name+"/TagWrapper propagates error", func(t *testing.T) {
			t.Parallel()
			want := errors.New("boom")
			err := tagger.TagWrapper(t.Context(), "k", "v", func(context.Context) error { return want })
			if !errors.Is(err, want) {
				t.Fatalf("err = %v, want %v", err, want)
			}
		})
	}
}

func TestPyroscopeTaggerSetsPprofLabels(t *testing.T) {
	t.Parallel()

	err := NewPyroscopeTagger().TagWrapper(t.Context(), "tenant", "acme", func(ctx context.Context) error {
		got, ok := pprof.Label(ctx, "tenant")
		if !ok || got != "acme" {
			t.Errorf("label tenant = %q, %v; want acme, true", got, ok)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPprofTaggerDoesNotSetLabels(t *testing.T) {
	t.Parallel()

	err := NewPprofTagger().TagWrapper(t.Context(), "tenant", "acme", func(ctx context.Context) error {
		if _, ok := pprof.Label(ctx, "tenant"); ok {
			t.Error("pprof tagger is documented as no-op and must not add labels")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
