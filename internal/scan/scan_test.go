//go:build darwin

package scan

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func TestPathValidatesOptions(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		options Options
		want    string
	}{
		{name: "negative top", options: Options{Top: -1, Workers: 1}, want: "top must not be negative"},
		{name: "zero workers", options: Options{Workers: 0}, want: "workers must be between"},
		{name: "too many workers", options: Options{Workers: 129}, want: "workers must be between"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := Path(t.TempDir(), test.options)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("Path() error = %v, want containing %q", err, test.want)
			}
		})
	}
}

func TestPathHandlesSparseHardLinkedAndSymlinkedFiles(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	nested := filepath.Join(root, "nested")
	if err := os.Mkdir(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	regular := filepath.Join(nested, "regular")
	if err := os.WriteFile(regular, []byte("abc"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(regular, filepath.Join(nested, "hard-link")); err != nil {
		t.Fatal(err)
	}
	sparse := filepath.Join(root, "sparse")
	file, err := os.Create(sparse)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate(1 << 20); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(regular, filepath.Join(root, "symlink")); err != nil {
		t.Fatal(err)
	}

	result, err := Path(root, Options{Top: 10, Workers: 2, OneFileSystem: true})
	if err != nil {
		t.Fatalf("Path() error = %v", err)
	}
	if result.Files != 2 {
		t.Errorf("Files = %d, want 2", result.Files)
	}
	if result.Directories != 2 {
		t.Errorf("Directories = %d, want 2", result.Directories)
	}
	if result.DuplicateHardLinks != 1 {
		t.Errorf("DuplicateHardLinks = %d, want 1", result.DuplicateHardLinks)
	}
	if result.ApparentBytes < (1<<20)+3 {
		t.Errorf("ApparentBytes = %d, want at least %d", result.ApparentBytes, (1<<20)+3)
	}
	if result.FallbackDirectories != 0 {
		t.Errorf("FallbackDirectories = %d, want 0 on APFS", result.FallbackDirectories)
	}
}

func TestAddEntryTracksAPFSMetrics(t *testing.T) {
	t.Parallel()
	var item Item
	item.addEntry(entry{
		kind:         kindRegular,
		links:        1,
		allocated:    8192,
		private:      4096,
		privateKnown: true,
		extFlags:     extFlagSparse,
	})
	if item.ImmediateReclaimableBytes != 4096 || item.ReclaimableFiles != 1 {
		t.Fatalf("reclaimable metrics = %#v", item)
	}
	if item.CloneFiles != 0 {
		t.Fatalf("CloneFiles = %d, want 0 for an unshared clone ID", item.CloneFiles)
	}
	if item.SparseFiles != 1 {
		t.Fatalf("SparseFiles = %d, want 1", item.SparseFiles)
	}
}

func TestAddEntryDoesNotCallHardLinkedStorageImmediatelyReclaimable(t *testing.T) {
	t.Parallel()
	var item Item
	item.addEntry(entry{
		kind:         kindRegular,
		links:        2,
		allocated:    8192,
		private:      8192,
		privateKnown: true,
	})
	if item.ImmediateReclaimableBytes != 0 || item.ReclaimableFiles != 0 {
		t.Fatalf("hard-linked reclaimable metrics = %#v", item)
	}
}

func TestAddEntrySeparatesConfirmedClonesFromSharedBlockCandidates(t *testing.T) {
	t.Parallel()
	var item Item
	item.addEntry(entry{kind: kindRegular, links: 1, extFlags: extFlagMayShareBlocks})
	item.addEntry(entry{kind: kindRegular, links: 1, extFlags: extFlagSharesAllBlocks})
	if item.SharedBlockFiles != 1 {
		t.Fatalf("SharedBlockFiles = %d, want 1", item.SharedBlockFiles)
	}
	if item.CloneFiles != 1 {
		t.Fatalf("CloneFiles = %d, want 1", item.CloneFiles)
	}
}

func TestPathDoesNotTraverseDirectorySymlinks(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	nested := filepath.Join(root, "nested")
	if err := os.Mkdir(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "outside"), []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(nested, "outside-link")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root, filepath.Join(nested, "cycle")); err != nil {
		t.Fatal(err)
	}

	options := Options{Top: 1, Workers: 4, OneFileSystem: true}
	result, err := Path(root, options)
	if err != nil {
		t.Fatal(err)
	}
	if result.Files != 0 || result.Directories != 2 || len(result.Errors) != 0 {
		t.Errorf("unexpected scan totals for directory symlinks: %+v", result)
	}
	if _, err := Path(link, options); err == nil || !strings.Contains(err.Error(), "path is not a directory") {
		t.Errorf("Path(symlink root) error = %v, want a directory error", err)
	}
}

func TestSkipEntryMountPolicy(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name          string
		entry         entry
		oneFileSystem bool
		wantSkip      bool
	}{
		{name: "automount trigger", entry: entry{mount: dirMountStatusTrigger}, wantSkip: true},
		{name: "local directory", entry: entry{device: 1}, oneFileSystem: true},
		{name: "mount on same device", entry: entry{mount: dirMountStatusMountPoint, device: 1}, oneFileSystem: true, wantSkip: true},
		{name: "different device", entry: entry{device: 2}, oneFileSystem: true, wantSkip: true},
		{name: "mounted filesystem allowed", entry: entry{mount: dirMountStatusMountPoint, device: 2}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			s := scanner{options: Options{OneFileSystem: test.oneFileSystem}, rootDev: 1}
			skipped := s.skipEntry(test.entry)
			if count := s.skippedMounts.Load(); skipped != test.wantSkip || (count == 1) != test.wantSkip {
				t.Errorf("skipEntry() = %v, skippedMounts = %d, want skip = %v", skipped, count, test.wantSkip)
			}
		})
	}
}

func TestFallbackDirectoryDoesNotFollowSymlinks(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "file"), []byte("abc"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("missing", filepath.Join(root, "dangling")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "directory"), 0o700); err != nil {
		t.Fatal(err)
	}
	fd, err := unix.Open(root, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)

	entries, err := fallbackDirectory(fd)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]entryKind{"file": kindRegular, "dangling": kindSymlink, "directory": kindDirectory}
	if len(entries) != len(want) {
		t.Fatalf("got %d entries, want %d", len(entries), len(want))
	}
	for _, entry := range entries {
		kind, ok := want[entry.name]
		if !ok || entry.kind != kind {
			t.Errorf("unexpected entry %q with kind %v", entry.name, entry.kind)
		}
		delete(want, entry.name)
		if entry.name == "file" && entry.apparent != 3 {
			t.Errorf("regular file apparent bytes = %d, want 3", entry.apparent)
		}
	}
}
