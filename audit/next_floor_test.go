package audit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// openAppend reports the open failure rather than returning a half-open
// sink: a directory standing where the journal file should be makes the
// append-only open fail, and the error names the journal.
func TestOpenAppendReportsOpenFailure(t *testing.T) {
	_, err := openAppend(t.TempDir())
	if err == nil {
		t.Fatal("openAppend succeeded on a directory")
	}
	if want := "audit: open journal"; !strings.Contains(err.Error(), want) {
		t.Errorf("error %q does not name %q", err, want)
	}
}

// loadJournal surfaces the read failure for a journal that cannot be read
// at all (here a directory), so a broken journal path is reported rather
// than read as an empty one — only a missing file is empty.
func TestLoadJournalReportsReadFailure(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "blocker"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := loadJournal(dir)
	if err == nil {
		t.Fatal("loadJournal succeeded on a directory")
	}
	if want := "audit: read journal"; !strings.Contains(err.Error(), want) {
		t.Errorf("error %q does not name %q", err, want)
	}
}
