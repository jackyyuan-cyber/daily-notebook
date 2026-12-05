package main

// Large files (videos) sync as their own objects, files/<file>, streamed in
// and out so a 500 MB video is never held in memory. With encryption on they
// are sealed in 1 MB chunks: each chunk's nonce is random and its index and
// a last-chunk flag are authenticated, so chunks cannot be reordered,
// dropped or cut off unnoticed.

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	cos "github.com/tencentyun/cos-go-sdk-v5"
)

const (
	fileDir       = "files/"
	fileChunk     = 1 << 20
	chunkOverhead = 4 + 12 + 16 // length, nonce, GCM tag
)

var fileMagic = []byte("DNF1")

func sealedSize(plain int64) int64 {
	chunks := (plain + fileChunk - 1) / fileChunk
	return int64(len(fileMagic)) + plain + chunks*chunkOverhead
}

func chunkAAD(index uint64, last bool) []byte {
	aad := make([]byte, 9)
	binary.BigEndian.PutUint64(aad, index)
	if last {
		aad[8] = 1
	}
	return aad
}

// sealStream encrypts r (exactly size bytes) as a stream of sealed chunks.
func sealStream(key []byte, r io.Reader, size int64) (io.Reader, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	pr, pw := io.Pipe()
	go func() {
		if _, err := pw.Write(fileMagic); err != nil {
			pw.CloseWithError(err)
			return
		}
		buf := make([]byte, fileChunk)
		var index uint64
		remaining := size
		for remaining > 0 {
			n := int64(fileChunk)
			if remaining < n {
				n = remaining
			}
			if _, err := io.ReadFull(r, buf[:n]); err != nil {
				pw.CloseWithError(err)
				return
			}
			remaining -= n
			nonce := make([]byte, gcm.NonceSize())
			_, _ = rand.Read(nonce)
			var head [4]byte
			binary.BigEndian.PutUint32(head[:], uint32(n))
			out := append(head[:], nonce...)
			out = gcm.Seal(out, nonce, buf[:n], chunkAAD(index, remaining == 0))
			if _, err := pw.Write(out); err != nil {
				return
			}
			index++
		}
		pw.Close()
	}()
	return pr, nil
}

// openStream decrypts a stream written by sealStream into w.
func openStream(key []byte, r io.Reader, w io.Writer) error {
	block, err := aes.NewCipher(key)
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	magic := make([]byte, len(fileMagic))
	if _, err := io.ReadFull(r, magic); err != nil || !bytes.Equal(magic, fileMagic) {
		return errors.New("文件未加密或格式不正确")
	}
	br := &peekReader{r: r}
	var index uint64
	nonce := make([]byte, gcm.NonceSize())
	for {
		var head [4]byte
		if _, err := io.ReadFull(br, head[:]); err != nil {
			if errors.Is(err, io.EOF) && index > 0 {
				return errors.New("文件被截断")
			}
			if errors.Is(err, io.EOF) {
				return nil // an empty file
			}
			return err
		}
		n := binary.BigEndian.Uint32(head[:])
		if n == 0 || n > fileChunk {
			return errors.New("文件块长度不正确")
		}
		if _, err := io.ReadFull(br, nonce); err != nil {
			return err
		}
		sealed := make([]byte, int(n)+gcm.Overhead())
		if _, err := io.ReadFull(br, sealed); err != nil {
			return err
		}
		last := br.atEOF()
		plain, err := gcm.Open(nil, nonce, sealed, chunkAAD(index, last))
		if err != nil {
			return fmt.Errorf("解密第 %d 块失败：%w", index, err)
		}
		if _, err := w.Write(plain); err != nil {
			return err
		}
		if last {
			return nil
		}
		index++
	}
}

// peekReader tells whether the underlying stream has ended.
type peekReader struct {
	r    io.Reader
	next []byte
	eof  bool
}

func (p *peekReader) Read(b []byte) (int, error) {
	if len(p.next) > 0 {
		n := copy(b, p.next)
		p.next = p.next[n:]
		return n, nil
	}
	if p.eof {
		return 0, io.EOF
	}
	return p.r.Read(b)
}

func (p *peekReader) atEOF() bool {
	if len(p.next) > 0 {
		return false
	}
	if p.eof {
		return true
	}
	buf := make([]byte, 1)
	n, err := io.ReadFull(p.r, buf)
	if n > 0 {
		p.next = buf[:n]
		return false
	}
	if err != nil {
		p.eof = true
	}
	return p.eof
}

// ---------- Backends ----------

func (b *cosBackend) putStream(ctx context.Context, key string, r io.Reader, size int64) error {
	_, err := b.c.Object.Put(ctx, b.prefix+key, r, &cos.ObjectPutOptions{
		ObjectPutHeaderOptions: &cos.ObjectPutHeaderOptions{ContentType: "application/octet-stream", ContentLength: size},
	})
	return err
}

func (b *cosBackend) getStream(ctx context.Context, key string) (io.ReadCloser, error) {
	resp, err := b.c.Object.Get(ctx, b.prefix+key, nil)
	if err != nil {
		if cos.IsNotFoundError(err) {
			return nil, errNotFound
		}
		return nil, err
	}
	return resp.Body, nil
}

type streamBackend interface {
	putStream(ctx context.Context, key string, r io.Reader, size int64) error
	getStream(ctx context.Context, key string) (io.ReadCloser, error)
}

// ---------- Cloud methods ----------

// PushFile uploads a media file (from PathUserData/media) to the storage.
func (c *Cloud) PushFile(ctx context.Context, file string) error {
	be, key, err := c.active()
	if err != nil {
		return err
	}
	p, err := mediaPath(file)
	if err != nil {
		return err
	}
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	var body io.Reader = f
	size := st.Size()
	if key != nil {
		if body, err = sealStream(key, f, size); err != nil {
			return err
		}
		size = sealedSize(size)
	}
	return friendly(be.(streamBackend).putStream(ctx, fileObject(file, key != nil), body, size))
}

// PullFile downloads a media file into PathUserData/media.
func (c *Cloud) PullFile(ctx context.Context, file string) error {
	be, key, err := c.active()
	if err != nil {
		return err
	}
	dst, err := mediaPath(file)
	if err != nil {
		return err
	}
	rc, err := be.(streamBackend).getStream(ctx, fileObject(file, key != nil))
	if errors.Is(err, errNotFound) {
		return errors.New("云端还没有这个视频（可能另一台设备尚未上传完）")
	} else if err != nil {
		return friendly(err)
	}
	defer rc.Close()
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".pull-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if key != nil {
		err = openStream(key, rc, tmp)
	} else {
		_, err = io.Copy(tmp, rc)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dst)
}

// DeleteFile removes a media file from the storage; a missing one is fine.
func (c *Cloud) DeleteFile(ctx context.Context, file string) error {
	if strings.ContainsAny(file, "/\\") {
		return fmt.Errorf("非法文件名：%s", file)
	}
	be, key, err := c.active()
	if err != nil {
		return err
	}
	if err := be.del(ctx, fileObject(file, key != nil)); err != nil && !errors.Is(err, errNotFound) {
		return friendly(err)
	}
	return nil
}

// fileObject is a media file's object key. Encrypted remotes drop the
// extension, so the storage shows only same-looking ciphertext and never
// what kind of file each one is (the extension stays in the encrypted row).
func fileObject(file string, encrypted bool) string {
	if encrypted {
		return fileDir + strings.TrimSuffix(file, filepath.Ext(file))
	}
	return fileDir + file
}
