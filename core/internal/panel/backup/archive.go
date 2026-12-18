// Package backup writes and restores snapshots of the panel database: a
// gzip-compressed tar archive holding a manifest, a consistent SQLite copy
// of the panel and, only when asked for, the key that seals user keys. An
// archive may be encrypted with a passphrase (age, scrypt). The panel runs
// scheduled snapshots with Scheduler; `veil panel backup` and `veil panel
// restore` use Create and Restore.
package backup

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"filippo.io/age"
)

// FormatVersion is the archive layout this build writes and reads.
const FormatVersion = 1

// Archive entry names. The manifest comes first, so a reader can refuse an
// archive before extracting the database.
const (
	manifestName = "manifest.json"
	keyName      = "panel.key"
	dbName       = "panel.db"
	// maxSmallEntry caps the manifest and key, which are read into memory.
	maxSmallEntry = 64 << 10
)

// ageMagic starts every age-encrypted file.
var ageMagic = []byte("age-encryption.org/")

// Errors of reading an archive.
var (
	ErrNotSnapshot     = errors.New("backup: not a panel snapshot")
	ErrEncrypted       = errors.New("backup: the snapshot is encrypted; give its passphrase")
	ErrWrongPassphrase = errors.New("backup: wrong passphrase")
)

// Manifest describes a snapshot.
type Manifest struct {
	Format        int       `json:"format"`
	CreatedAt     time.Time `json:"created_at"`
	SchemaVersion int       `json:"schema_version"`
	PanelVersion  string    `json:"panel_version"`
	// Source is the database the snapshot was taken from: sqlite or
	// postgres. Either way the snapshot is a SQLite database.
	Source string `json:"source"`
	HasKey bool   `json:"has_key"`
}

// writeArchive writes m, key (when not nil) and the database file at
// dbPath to w as a tar.gz, encrypted for passphrase when it is set.
func writeArchive(w io.Writer, m Manifest, dbPath string, key []byte, passphrase string) error {
	out := io.WriteCloser(nopCloser{w})
	if passphrase != "" {
		r, err := age.NewScryptRecipient(passphrase)
		if err != nil {
			return fmt.Errorf("backup: %w", err)
		}
		if out, err = age.Encrypt(w, r); err != nil {
			return fmt.Errorf("backup: encrypt: %w", err)
		}
	}
	gz := gzip.NewWriter(out)
	tw := tar.NewWriter(gz)
	m.HasKey = key != nil
	manifest, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if err := addBytes(tw, manifestName, manifest, m.CreatedAt); err != nil {
		return err
	}
	if key != nil {
		if err := addBytes(tw, keyName, key, m.CreatedAt); err != nil {
			return err
		}
	}
	if err := addFile(tw, dbName, dbPath, m.CreatedAt); err != nil {
		return err
	}
	for _, c := range []io.Closer{tw, gz, out} {
		if err := c.Close(); err != nil {
			return fmt.Errorf("backup: write archive: %w", err)
		}
	}
	return nil
}

func addBytes(tw *tar.Writer, name string, b []byte, at time.Time) error {
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(b)), ModTime: at}); err != nil {
		return fmt.Errorf("backup: write archive: %w", err)
	}
	_, err := tw.Write(b)
	return err
}

func addFile(tw *tar.Writer, name, path string, at time.Time) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("backup: %w", err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return fmt.Errorf("backup: %w", err)
	}
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: st.Size(), ModTime: at}); err != nil {
		return fmt.Errorf("backup: write archive: %w", err)
	}
	if _, err := io.Copy(tw, f); err != nil {
		return fmt.Errorf("backup: write archive: %w", err)
	}
	return nil
}

// readArchive reads an archive from r, writing its database to dbOut (a
// new file, owner-only). It returns the manifest and the key, nil when the
// archive holds none. check, called once the manifest is read, may refuse
// the archive before the database is extracted.
func readArchive(r io.Reader, dbOut, passphrase string, check func(Manifest) error) (Manifest, []byte, error) {
	var m Manifest
	br := bufio.NewReader(r)
	if head, _ := br.Peek(len(ageMagic)); bytes.Equal(head, ageMagic) {
		if passphrase == "" {
			return m, nil, ErrEncrypted
		}
		id, err := age.NewScryptIdentity(passphrase)
		if err != nil {
			return m, nil, fmt.Errorf("backup: %w", err)
		}
		plain, err := age.Decrypt(br, id)
		if errors.Is(err, age.ErrIncorrectIdentity) {
			return m, nil, ErrWrongPassphrase
		}
		if err != nil {
			return m, nil, fmt.Errorf("backup: decrypt: %w", err)
		}
		br = bufio.NewReader(plain)
	}
	gz, err := gzip.NewReader(br)
	if err != nil {
		return m, nil, ErrNotSnapshot
	}
	tr := tar.NewReader(gz)
	var key []byte
	for seen := 0; ; seen++ {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return m, nil, fmt.Errorf("%w: no database in the archive", ErrNotSnapshot)
		}
		if err != nil {
			return m, nil, fmt.Errorf("backup: read archive: %w", err)
		}
		switch {
		case seen == 0 && h.Name != manifestName, seen > 0 && h.Name == manifestName:
			return m, nil, ErrNotSnapshot
		case h.Name == manifestName:
			if err := readJSON(tr, &m); err != nil || m.Format == 0 {
				return m, nil, ErrNotSnapshot
			}
			if m.Format > FormatVersion {
				return m, nil, fmt.Errorf("%w: format %d is newer than this build reads", ErrNotSnapshot, m.Format)
			}
			if err := check(m); err != nil {
				return m, nil, err
			}
		case h.Name == keyName:
			if key, err = readSmall(tr); err != nil {
				return m, nil, err
			}
		case h.Name == dbName:
			return m, key, extract(tr, dbOut)
		}
	}
}

// readSmall reads a whole entry kept in memory. One over maxSmallEntry is
// refused rather than cut, so a key is never restored as its prefix.
func readSmall(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxSmallEntry+1))
	switch {
	case err != nil:
		return nil, fmt.Errorf("backup: read archive: %w", err)
	case len(b) > maxSmallEntry:
		return nil, fmt.Errorf("%w: an entry is over %d bytes", ErrNotSnapshot, maxSmallEntry)
	}
	return b, nil
}

func readJSON(r io.Reader, v any) error {
	b, err := readSmall(r)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// extract writes r to a new owner-only file at path.
func extract(r io.Reader, path string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("backup: %w", err)
	}
	_, err = io.Copy(f, r)
	if serr := f.Sync(); err == nil {
		err = serr
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("backup: extract database: %w", err)
	}
	return nil
}

type nopCloser struct{ io.Writer }

func (nopCloser) Close() error { return nil }
