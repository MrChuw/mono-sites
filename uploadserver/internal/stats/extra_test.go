package stats

import (
	"errors"
	"testing"
	"time"
)

func TestPreviewDurationEMA(t *testing.T) {
	resetState()
	t.Cleanup(resetState)

	NotePreviewDuration(0)
	NotePreviewDuration(-10)
	if got := PreviewDurationEMA(); got != 0 {
		t.Fatalf("non-positive samples should be ignored, EMA = %v", got)
	}
	NotePreviewDuration(100)
	if got := PreviewDurationEMA(); got != 100*time.Millisecond {
		t.Fatalf("first sample EMA = %v, want 100ms", got)
	}
	NotePreviewDuration(200)
	if want := (3*100 + 200) / 4; PreviewDurationEMA() != time.Duration(want)*time.Millisecond {
		t.Fatalf("second sample EMA = %v, want %dms", PreviewDurationEMA(), want)
	}
	NotePreviewDuration(400)
	if want := (3*125 + 400) / 4; PreviewDurationEMA() != time.Duration(want)*time.Millisecond {
		t.Fatalf("third sample EMA = %v, want %dms", PreviewDurationEMA(), want)
	}
}

func TestPreviewQueueDepth(t *testing.T) {
	resetState()
	t.Cleanup(resetState)
	SetPreviewQueueDepth(7)
	if got := PreviewQueueDepth(); got != 7 {
		t.Fatalf("queue depth = %d, want 7", got)
	}
	SetPreviewQueueDepth(0)
	if got := PreviewQueueDepth(); got != 0 {
		t.Fatalf("queue depth = %d, want 0", got)
	}
}

func TestNoteBusy(t *testing.T) {
	resetState()
	t.Cleanup(resetState)

	noteBusy(nil)
	noteBusy(errors.New("some other failure"))
	if got := BusyErrors(); got != 0 {
		t.Fatalf("busy errors = %d, want 0", got)
	}
	noteBusy(errors.New("SQLITE_BUSY"))
	noteBusy(errors.New("database is locked: sqlite_busy"))
	if got := BusyErrors(); got != 2 {
		t.Fatalf("busy errors = %d, want 2", got)
	}
}

func TestClassifyMIMEExtras(t *testing.T) {
	for _, tc := range []struct {
		mime, want string
	}{
		{"application/x-tar", ClassArchive},
		{"application/gzip", ClassArchive},
		{"application/x-bzip2", ClassArchive},
		{"application/x-xz", ClassArchive},
		{"application/vnd.openxmlformats-officedocument.presentationml.presentation", ClassDoc},
		{"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", ClassDoc},
		{"application/rtf", ClassDoc},
		{"application/xml", ClassDoc},
		{"application/octet-stream", ClassOther},
	} {
		if got := ClassifyMIME(tc.mime); got != tc.want {
			t.Errorf("ClassifyMIME(%q) = %q, want %q", tc.mime, got, tc.want)
		}
	}
	for _, tc := range []struct {
		ext  string
		want string
	}{
		{".WEBP", ClassWEBP}, {".JPG", ClassJPG}, {".jpeg", ClassJPG}, {".txt", ClassBytePlot},
	} {
		if got := ClassifyPreviewExt(tc.ext); got != tc.want {
			t.Errorf("ClassifyPreviewExt(%q) = %q, want %q", tc.ext, got, tc.want)
		}
	}
}
