package diaglog

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"testing"
	"time"
)

func TestBoundedNewestFirstAndExpiry(t *testing.T) {
	var j journal
	now := time.Now()
	for i := 0; i < Capacity+2; i++ {
		j.add(Entry{ID: fmt.Sprint(i), Time: now})
	}
	rows := j.snapshot(now)
	if len(rows) != Capacity || rows[0].ID != fmt.Sprint(Capacity+1) || rows[Capacity-1].ID != "2" {
		t.Fatal("wrong capacity or order")
	}
	if len(j.snapshot(now.Add(MaxAge+time.Second))) != 0 {
		t.Fatal("expired records returned")
	}
}
func TestClassifyWithoutRawError(t *testing.T) {
	for _, c := range []struct {
		e error
		r Reason
	}{
		{fmt.Errorf("secret: %w", context.DeadlineExceeded), Timeout},
		{fmt.Errorf("secret: %w", fs.ErrPermission), Permission},
		{errors.New("PROPFIND: 403 secret"), Permission},
		{errors.New("https://admin:password@example.invalid"), Other},
	} {
		if got := Classify(c.e); got != c.r || strings.Contains(string(got), "secret") {
			t.Errorf("classification %q, want %q", got, c.r)
		}
	}
}
