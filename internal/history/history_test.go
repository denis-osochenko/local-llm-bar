package history

import (
	"reflect"
	"sync"
	"testing"

	"github.com/denis-osochenko/local-llm-bar/internal/sample"
)

func mk(vals ...int64) []sample.Sample {
	out := make([]sample.Sample, 0, len(vals))
	for _, v := range vals {
		out = append(out, sample.Sample{T: v})
	}
	return out
}

func tsOf(ss []sample.Sample) []int64 {
	out := make([]int64, 0, len(ss))
	for _, s := range ss {
		out = append(out, s.T)
	}
	return out
}

func TestEmpty(t *testing.T) {
	b := New(3)
	got := b.Since(0)
	if got == nil || len(got) != 0 {
		t.Fatalf("Since(0) on empty = %#v, want empty non-nil slice", got)
	}
	if _, ok := b.Latest(); ok {
		t.Fatal("Latest() on empty: ok = true, want false")
	}
}

func TestSinceFilters(t *testing.T) {
	b := New(10)
	for _, s := range mk(1000, 2000, 3000) {
		b.Add(s)
	}
	if got := tsOf(b.Since(1000)); !reflect.DeepEqual(got, []int64{2000, 3000}) {
		t.Errorf("Since(1000) = %v, want [2000 3000]", got)
	}
	if got := tsOf(b.Since(0)); !reflect.DeepEqual(got, []int64{1000, 2000, 3000}) {
		t.Errorf("Since(0) = %v, want [1000 2000 3000]", got)
	}
	if got := b.Since(3000); len(got) != 0 {
		t.Errorf("Since(3000) = %v, want empty", tsOf(got))
	}
}

func TestWrapAround(t *testing.T) {
	b := New(3)
	for _, s := range mk(1, 2, 3, 4, 5) {
		b.Add(s)
	}
	if got := tsOf(b.Since(0)); !reflect.DeepEqual(got, []int64{3, 4, 5}) {
		t.Errorf("Since(0) = %v, want [3 4 5]", got)
	}
	last, ok := b.Latest()
	if !ok || last.T != 5 {
		t.Errorf("Latest() = (T=%d, %v), want (T=5, true)", last.T, ok)
	}
}

func TestSinceReturnsCopy(t *testing.T) {
	b := New(3)
	for _, s := range mk(1, 2, 3) {
		b.Add(s)
	}
	got := b.Since(0)
	got[0].T = 999
	if again := tsOf(b.Since(0)); !reflect.DeepEqual(again, []int64{1, 2, 3}) {
		t.Errorf("buffer changed after mutating result: %v", again)
	}
}

func TestPanicsOnSmallCapacity(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("New(0) did not panic")
		}
	}()
	New(0)
}

func TestConcurrent(t *testing.T) {
	b := New(3600)
	var wg sync.WaitGroup
	wg.Add(5)
	go func() {
		defer wg.Done()
		for i := int64(1); i <= 10000; i++ {
			b.Add(sample.Sample{T: i})
		}
	}()
	for r := 0; r < 4; r++ {
		go func() {
			defer wg.Done()
			for i := 0; i < 10000; i++ {
				_ = b.Since(0)
				_, _ = b.Latest()
			}
		}()
	}
	wg.Wait()
	if last, ok := b.Latest(); !ok || last.T != 10000 {
		t.Errorf("Latest() = (T=%d, %v), want (T=10000, true)", last.T, ok)
	}
}
