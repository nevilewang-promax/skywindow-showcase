package app

import (
	"bytes"
	"testing"
	"time"

	"skywindow/internal/render"
	"skywindow/internal/store"
)

func TestRenderCache(t *testing.T) {
	start := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	s := New(start, "idle")
	for i := 1; i < 60; i++ {
		s.Tick(start.Add(time.Duration(i) * time.Second))
	}
	if st := s.RenderStats(); st.Count != 1 || st.Skipped != 59 {
		t.Fatal(st)
	}
	s.Tick(start.Add(time.Minute))
	if st := s.RenderStats(); st.Count != 2 || st.TotalMicros < st.LastMicros {
		t.Fatal(st)
	}
	s = New(start, "single")
	a, orig := s.Read()
	if a.Aircraft == nil || a.Aircraft.FR24URL == nil {
		t.Fatal(a)
	}
	for _, on := range []bool{false, true} {
		if _, err := s.ApplySettings(func(p *store.Preferences) error { p.QR = on; return nil }); err != nil {
			t.Fatal(err)
		}
		c, img := s.Read()
		if (c.Aircraft.FR24URL != nil) != on || bytes.Equal(orig, img) != on || !bytes.Equal(img, render.PNG(c)) {
			t.Fatal("QR snapshot", on)
		}
	}
}
func TestCachedImageMatchesFullRender(t *testing.T) {
	start := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	s := New(start, "")
	for _, sec := range []int{1, 9, 10, 29, 30, 44, 45, 46, 60, 104, 105, 106, 119, 120} {
		s.Tick(start.Add(time.Duration(sec) * time.Second))
		c, b := s.Read()
		if !bytes.Equal(b, render.PNG(c)) {
			t.Fatal("incorrect frame at", sec, c.Status)
		}
	}
}

func BenchmarkIdleTick(b *testing.B) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	s := New(now, "idle")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.Tick(now.Add(time.Duration(i%60) * time.Second))
	}
}
func BenchmarkIdleFullPNG(b *testing.B) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	c, _ := New(now, "idle").Read()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		render.PNG(c)
	}
}
