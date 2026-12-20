package source

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"

	"github.com/klauspost/compress/zstd"
)

func compressedFixture(t *testing.T, content []byte) (Snapshot, *SnapshotReader) {
	t.Helper()
	home, discoverer := confirmedInspectFixture(t)
	p := filepath.Join(home, "sessions", "compressed.jsonl.zst")
	encoder, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	data := encoder.EncodeAll(content, nil)
	encoder.Close()
	if err := os.WriteFile(p, data, 0600); err != nil {
		t.Fatal(err)
	}
	snapshot, err := discoverer.Inspect(t.Context(), p, nil)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := NewSnapshotReader(home, 13)
	if err != nil {
		t.Fatal(err)
	}
	return snapshot, reader
}

func TestZstdSnapshotLogicalOffsetsCloseAndIdentity(t *testing.T) {
	content := bytes.Repeat([]byte("{\"type\":\"event_msg\"}\n"), 300)
	physical, reader := compressedFixture(t, content)
	view, logical, err := reader.OpenZstdSnapshot(t.Context(), physical)
	if err != nil {
		t.Fatal(err)
	}
	defer view.Close()
	if logical.Fingerprint.SizeBytes != int64(len(content)) || validateSnapshot(logical) != nil {
		t.Fatal("invalid logical snapshot")
	}
	var got []byte
	offset, err := view.Read(t.Context(), logical, 7, func(b []byte, _ bool) error { got = append(got, b...); return nil })
	if err != nil || offset != int64(len(content)) || !bytes.Equal(got, content[7:]) {
		t.Fatal("logical resume failed", err)
	}
	if err := os.WriteFile(physical.Path, []byte("replaced"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := view.Read(t.Context(), logical, 0, func([]byte, bool) error { t.Fatal("changed source delivered bytes"); return nil }); !errors.Is(err, ErrChangedDuringScan) {
		t.Fatal("identity fence lost", err)
	}
	view.Close()
	if len(view.decoded.data) != 0 {
		t.Fatal("decoded body retained")
	}
}

func TestZstdSnapshotRejectsCorruptionAndCancellation(t *testing.T) {
	physical, reader := compressedFixture(t, bytes.Repeat([]byte("x"), 4096))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := reader.OpenZstdSnapshot(ctx, physical); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation ignored", err)
	}
	data, err := os.ReadFile(physical.Path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(physical.Path, data[:len(data)-1], 0600); err != nil {
		t.Fatal(err)
	}
	discoverer, err := NewDiscoverer(reader.home)
	if err != nil {
		t.Fatal(err)
	}
	physical, err = discoverer.Inspect(t.Context(), physical.Path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := reader.OpenZstdSnapshot(t.Context(), physical); !errors.Is(err, ErrInvalidCompressedSource) {
		t.Fatal("truncated frame accepted", err)
	}
}

func TestZstdSnapshotStreamsLargeArchiveWithBoundedReplay(t *testing.T) {
	physical, reader := compressedFixture(t, nil)
	file, err := os.Create(physical.Path)
	if err != nil {
		t.Fatal(err)
	}
	encoder, err := zstd.NewWriter(file, zstd.WithEncoderConcurrency(1))
	if err != nil {
		t.Fatal(err)
	}
	chunk := bytes.Repeat([]byte("x"), 1<<20)
	for range 257 {
		if _, err := encoder.Write(chunk); err != nil {
			t.Fatal(err)
		}
	}
	if err := encoder.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	discoverer, err := NewDiscoverer(reader.home)
	if err != nil {
		t.Fatal(err)
	}
	physical, err = discoverer.Inspect(t.Context(), physical.Path, nil)
	if err != nil {
		t.Fatal(err)
	}
	reader.chunkBytes = 1 << 20
	view, logical, err := reader.OpenZstdSnapshot(t.Context(), physical)
	if err != nil {
		t.Fatal(err)
	}
	defer view.Close()
	if logical.Fingerprint.SizeBytes != 257<<20 {
		t.Fatal("logical size", logical.Fingerprint.SizeBytes)
	}
	var offset int64
	for offset < logical.Fingerprint.SizeBytes {
		result, err := view.ReadLimited(t.Context(), logical, offset, 8<<20, func(b []byte, _ bool) error {
			if !bytes.Equal(b, chunk[:len(b)]) {
				return io.ErrUnexpectedEOF
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.Offset <= offset {
			t.Fatal("no progress")
		}
		offset = result.Offset
		if offset < logical.Fingerprint.SizeBytes {
			offset--
		} // 未完行会回退，不能每批从归档开头重解码。
		if len(view.decoded.data) > 9<<20 {
			t.Fatal("retained more than current batch")
		}
	}
	if view.decoded.input.bytes > 3*physical.Fingerprint.SizeBytes {
		t.Fatal("sequential batches replayed entire archive")
	}
}

func TestZstdRewindAfterPartialRead(t *testing.T) {
	// 使用难以压缩的归档，覆盖完整流校验后切回小块读取和回退。
	data := make([]byte, 2<<20)
	rand.NewChaCha8([32]byte{}).Read(data)
	physical, reader := compressedFixture(t, data)
	reader.chunkBytes = 4096
	view, logical, err := reader.OpenZstdSnapshot(t.Context(), physical)
	if err != nil {
		t.Fatal(err)
	}
	defer view.Close()
	for _, offset := range []int64{0, 8192, int64(len(data)) - 8192, 19} {
		var got []byte
		_, err := view.ReadLimited(t.Context(), logical, offset, 8192, func(b []byte, _ bool) error { got = append(got, b...); return nil })
		if err != nil || !bytes.Equal(got, data[offset:offset+8192]) {
			t.Fatalf("read at %d after seek: %v, bytes=%d", offset, err, len(got))
		}
	}
}
