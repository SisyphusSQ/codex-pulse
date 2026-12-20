package source

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/klauspost/compress/zstd"
)

// MaxZstdWindowBytes 限制 decoder 工作窗口，不限制归档总长度。
const MaxZstdWindowBytes = 256 << 20

// ErrInvalidCompressedSource 表示损坏、截断或窗口超过内存预算的来源。
var ErrInvalidCompressedSource = errors.New("invalid compressed rollout")

type decodedSnapshot struct {
	data              []byte // 仅保留上一批，供未完成 JSONL 行回退重读。
	base              int64
	physical, logical Snapshot
	reader            *SnapshotReader
	file              *os.File
	decoder           *zstd.Decoder
	input             *contextDecoder
	buffered          *bufio.Reader
	closeFile         func()
	accountedBytes    int64
}

// OpenZstdSnapshot 流式验证完整归档，再从头提供逻辑 JSONL 字节视图。
// 两遍解码换取有界内存和发布前完整性，不创建磁盘正文副本；调用者必须 Close。
func (reader *SnapshotReader) OpenZstdSnapshot(ctx context.Context, physical Snapshot) (*SnapshotReader, Snapshot, error) {
	if _, err := reader.Read(ctx, physical, physical.Fingerprint.SizeBytes, func([]byte, bool) error { return nil }); err != nil {
		return nil, Snapshot{}, err
	}
	root, err := openConfirmedSnapshotRoot(reader.home)
	if err != nil {
		return nil, Snapshot{}, err
	}
	if !samePersistentRootIdentity(root.Identity(), reader.rootIdentity) {
		_ = root.Close()
		return nil, Snapshot{}, ErrHomeChanged
	}
	relative, err := filepath.Rel(reader.home, physical.Path)
	if err != nil {
		_ = root.Close()
		return nil, Snapshot{}, ErrUnsafeSource
	}
	file, closeFile, err := openSnapshotFile(root, relative)
	if err != nil {
		_ = root.Close()
		return nil, Snapshot{}, classifySourceOpenError(err)
	}
	closeSource := func() { closeFile(); _ = root.Close() }
	input := &contextDecoder{ctx: ctx, reader: io.NewSectionReader(file, 0, physical.Fingerprint.SizeBytes)}
	// 合并解码器对帧头、块头的小读。计数器在缓冲区下层，预读也计入物理开销。
	const replayBuffer = 64 << 10
	bufferSize := replayBuffer
	if physical.Fingerprint.SizeBytes >= 1<<20 {
		bufferSize = 256 << 10
	}
	buffered := bufio.NewReaderSize(input, bufferSize)
	decoder, err := zstd.NewReader(buffered, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(MaxZstdWindowBytes), zstd.WithDecoderLowmem(true))
	if err != nil {
		closeSource()
		return nil, Snapshot{}, errors.Join(ErrInvalidCompressedSource, err)
	}
	v := &decodedSnapshot{physical: physical, reader: reader, file: file, decoder: decoder, input: input, buffered: buffered, closeFile: closeSource}
	view := *reader
	view.decoded = v
	success := false
	defer func() {
		if !success {
			view.Close()
		}
	}()
	if _, err := view.verifyDecodedSource(ctx); err != nil {
		return nil, Snapshot{}, err
	}
	prefix, err := io.ReadAll(io.LimitReader(decoder, PrefixLimitBytes))
	defer clear(prefix)
	if err != nil {
		return nil, Snapshot{}, errors.Join(ErrInvalidCompressedSource, err)
	}
	size, err := io.Copy(io.Discard, decoder)
	if err != nil {
		return nil, Snapshot{}, errors.Join(ErrInvalidCompressedSource, err)
	}
	if _, err := view.verifyDecodedSource(ctx); err != nil {
		return nil, Snapshot{}, err
	}
	logical := physical
	sum := sha256.Sum256(prefix)
	logical.Fingerprint = buildFingerprint(physical.Fingerprint.DeviceID, physical.Fingerprint.Inode, size+int64(len(prefix)), physical.Fingerprint.MTimeNS, int64(len(prefix)), hex.EncodeToString(sum[:]))
	logical.Comparison = nil
	v.logical = logical
	// 第二遍可能只读取页头，使用小缓冲避免放大预读。
	if bufferSize > replayBuffer {
		v.buffered = bufio.NewReaderSize(input, replayBuffer)
	}
	if err := v.rewind(); err != nil {
		return nil, Snapshot{}, errors.Join(ErrInvalidCompressedSource, err)
	}
	success = true
	return &view, logical, nil
}

func (v *decodedSnapshot) rewind() error {
	v.input.reader = io.NewSectionReader(v.file, 0, v.physical.Fingerprint.SizeBytes)
	v.buffered.Reset(v.input)
	return v.decoder.Reset(v.buffered)
}

type contextDecoder struct {
	ctx    context.Context
	reader io.Reader
	bytes  int64
}

func (reader *contextDecoder) Read(p []byte) (int, error) {
	if err := reader.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := reader.reader.Read(p)
	reader.bytes += int64(n)
	return n, err
}

// Close 关闭解压视图及其来源文件，清除上一批正文。
func (reader *SnapshotReader) Close() {
	if reader != nil && reader.decoded != nil && reader.decoded.decoder != nil {
		v := reader.decoded
		v.decoder.Close()
		v.decoder = nil
		v.closeFile()
		clear(v.data)
		v.data = nil
	}
}

// Decoded 表示该 reader 已完整验证过压缩流，须按完整快照原子发布。
func (reader *SnapshotReader) Decoded() bool { return reader != nil && reader.decoded != nil }

func (reader *SnapshotReader) verifyDecodedSource(ctx context.Context) (int64, error) {
	v := reader.decoded
	proof, err := v.reader.read(ctx, v.physical, v.physical.Fingerprint.SizeBytes, nil, false, func([]byte, bool) error { return nil })
	if err != nil {
		return proof.BytesRead, err
	}
	stat, err := snapshotFileStat(v.file)
	if err == nil && !snapshotMatchesStat(v.physical, stat) {
		err = ErrChangedDuringScan
	}
	return proof.BytesRead, err
}

func (reader *SnapshotReader) readDecoded(ctx context.Context, snapshot Snapshot, start int64, budget *int64, consume func([]byte, bool) error) (result SnapshotReadResult, err error) {
	v := reader.decoded
	result.Offset = start
	if v.decoder == nil || snapshot.Path != v.logical.Path || snapshot.Fingerprint != v.logical.Fingerprint || start < 0 || start > snapshot.Fingerprint.SizeBytes {
		return result, ErrInvalidSnapshot
	}
	result.BytesRead, err = reader.verifyDecodedSource(ctx)
	if err != nil {
		return result, err
	}
	defer func() {
		result.BytesRead += v.input.bytes - v.accountedBytes
		v.accountedBytes = v.input.bytes
	}()
	if start < v.base || start > v.base+int64(len(v.data)) {
		if err := v.rewind(); err != nil {
			return result, err
		}
		if _, err := io.CopyN(io.Discard, contextReader(ctx, v.decoder), start); err != nil {
			return result, err
		}
		clear(v.data)
		v.data = nil
		v.base = start
	} else {
		tail := bytes.Clone(v.data[start-v.base:])
		clear(v.data)
		v.data, v.base = tail, start
	}
	end := snapshot.Fingerprint.SizeBytes
	if budget != nil {
		end = start + min(*budget, end-start)
	}
	buffer := make([]byte, reader.chunkBytes)
	defer clear(buffer)
	for result.Offset < end {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		next := min(end, result.Offset+int64(len(buffer)))
		cachedEnd := v.base + int64(len(v.data))
		if result.Offset >= cachedEnd {
			chunk := buffer[:next-result.Offset]
			if _, err := io.ReadFull(contextReader(ctx, v.decoder), chunk); err != nil {
				return result, errors.Join(ErrInvalidCompressedSource, err)
			}
			v.data = append(v.data, chunk...)
		} else {
			next = min(next, cachedEnd)
		}
		chunk := v.data[result.Offset-v.base : next-v.base]
		result.Offset, result.ContentBytes = next, next-start
		if err = consume(chunk, next == snapshot.Fingerprint.SizeBytes); err != nil {
			break
		}
		// 与 JSONL 单行上限一致；普通顺序读取也不能保留整个解压正文。
		replayBytes := int64(reader.chunkBytes)
		if budget != nil {
			replayBytes = min(*budget, (64<<20)+PrefixLimitBytes)
		}
		if int64(len(v.data)) > replayBytes {
			drop := int64(len(v.data)) - replayBytes
			copy(v.data, v.data[drop:])
			clear(v.data[len(v.data)-int(drop):])
			v.data = v.data[:len(v.data)-int(drop)]
			v.base += drop
		}
	}
	result.EOF = result.Offset == snapshot.Fingerprint.SizeBytes
	if result.EOF && err == nil {
		// 消费到逻辑末尾后仍须读取 frame 尾部，检查 checksum 和来源 EOF。
		if n, tailErr := v.decoder.Read(buffer[:1]); n != 0 || !errors.Is(tailErr, io.EOF) {
			return result, errors.Join(ErrInvalidCompressedSource, tailErr)
		}
		if start == result.Offset {
			err = consume(nil, true)
		}
	}
	proofBytes, proofErr := reader.verifyDecodedSource(ctx)
	result.BytesRead += proofBytes
	if proofErr != nil {
		err = proofErr
	}
	return result, err
}

func contextReader(ctx context.Context, reader io.Reader) *contextDecoder {
	return &contextDecoder{ctx: ctx, reader: reader}
}
