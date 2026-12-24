package results

import (
	"cachemeifyoucan/internal/dag"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func source(t *testing.T, value string) Source {
	t.Helper()
	path := filepath.Join(t.TempDir(), "source.parquet")
	if err := os.WriteFile(path, []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
	return Source{Path: path, Checksum: dag.Hash([]byte(value))}
}

func TestRetentionRestartIntegrityAndDeletion(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root, 100)
	if err != nil {
		t.Fatal(err)
	}
	id := "0123456789abcdef01234567"
	entries, err := s.Save(id, map[string]Source{"target": source(t, "output")})
	if err != nil {
		t.Fatal(err)
	}
	entries["target"] = Entry{} // Callers must not be able to mutate store metadata.
	s, err = Open(root, 100)
	if err != nil {
		t.Fatal(err)
	}
	b, entry, err := s.Get(id, "target")
	if err != nil || string(b) != "output" || entry.Size != 6 {
		t.Fatal(string(b), entry, err)
	}
	if err = os.WriteFile(filepath.Join(root, id, "target.parquet"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.Get(id, "target"); err == nil {
		t.Fatal("corruption accepted")
	}
	if err = s.Delete(id); err != nil {
		t.Fatal(err)
	}
	if s.Snapshot()["used_bytes"] != 0 {
		t.Fatal("storage accounting not released")
	}
	if _, _, err = s.Get(id, "target"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestQuotaAtomicityAndConcurrentAdmission(t *testing.T) {
	s, err := Open(t.TempDir(), 8)
	if err != nil {
		t.Fatal(err)
	}
	input := source(t, "12345678")
	if _, err = s.Save("0123456789abcdef01234567", map[string]Source{"a": input, "b": input}); err == nil {
		t.Fatal("over-budget output accepted")
	}
	if s.Snapshot()["used_bytes"] != 0 || len(s.List("0123456789abcdef01234567")) != 0 {
		t.Fatal("partial result published")
	}
	var wg sync.WaitGroup
	admitted := make(chan bool, 2)
	for _, id := range []string{"0123456789abcdef01234567", "1123456789abcdef01234567"} {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			_, err := s.Save(id, map[string]Source{"a": input})
			admitted <- err == nil
		}(id)
	}
	wg.Wait()
	close(admitted)
	count := 0
	for ok := range admitted {
		if ok {
			count++
		}
	}
	if count != 1 || s.Snapshot()["used_bytes"] != 8 {
		t.Fatal("quota raced", count, s.Snapshot())
	}
}

func TestInvalidNamesAndUnpublishedDiskUsage(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".pending-crash"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".pending-crash", "target.parquet"), []byte("occupied"), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(root, 8)
	if err != nil {
		t.Fatal(err)
	}
	if s.Snapshot()["used_bytes"] != 8 {
		t.Fatal("orphan storage ignored")
	}
	input := source(t, "new")
	for _, tc := range [][2]string{{"../escape", "target"}, {"0123456789abcdef01234567", "../escape"}, {"0123456789abcdef01234567", "target"}} {
		if _, err = s.Save(tc[0], map[string]Source{tc[1]: input}); err == nil {
			t.Fatal("unsafe or over-budget result accepted")
		}
	}
}
