package toolbox

// sweeper 单测：Retention=0（全部视为过期）→ 旧目录被删。

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSweepOnce(t *testing.T) {
	dir := t.TempDir()
	o := testOptions(dir)
	o.RetentionHours = 0
	tb := New(o)
	old := filepath.Join(tb.Workdir, "wmv_oldjob")
	if err := os.MkdirAll(old, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, "f"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	tb.Jobs.SweepOnce()
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("过期目录应被清扫")
	}
	if err := os.MkdirAll(tb.Workdir, 0o755); err != nil {
		t.Fatal(err)
	}
}
