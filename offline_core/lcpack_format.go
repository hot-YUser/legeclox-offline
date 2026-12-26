package offlinecore

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const (
	lcpackMagic   = "LCPK"
	lcpackVersion = 1
	lcpackFooter  = 16 // uint64 indexOffset + uint32 indexLen + 4-byte magic
)

// LcpackEntry describes one packed file inside a .lcpack archive.
type LcpackEntry struct {
	Path      string `json:"path"`                 // slash-separated relative asset path
	TargetDir string `json:"target_dir,omitempty"` // subdir under assetsRoot: "common", "winr", "dgs", etc.
	Offset    int64  `json:"offset"`               // byte offset inside .lcpack
	Size      int64  `json:"size"`                 // byte length
	PlatOff   int64  `json:"plat_off"`             // byte offset of uint32 LE m_TargetPlatform in uncompressed Block 0, or -1
}

// LcpackIndex sits at the tail of every .lcpack file right before the 16-byte footer.
type LcpackIndex struct {
	Version int           `json:"version"`
	PackID  string        `json:"pack_id"`
	Tier    string        `json:"tier"` // "common", "winr", "dgs"
	Entries []LcpackEntry `json:"entries"`
}

// LcpackWriteItem specifies a source file to write into a .lcpack archive.
type LcpackWriteItem struct {
	RelPath   string
	TargetDir string
	SrcPath   string
	RawBytes  []byte // if non-nil, used directly instead of SrcPath
	PlatOff   int64  // -1 if no m_TargetPlatform patching needed
}

// WriteLcpack creates a deterministic v1 .lcpack file and returns its byte size and SHA-256 hex digest.
func WriteLcpack(outPath, packID, tier string, items []LcpackWriteItem) (int64, string, error) {
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return 0, "", err
	}
	f, err := os.Create(outPath)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()

	h := sha256.New()
	mw := io.MultiWriter(f, h)
	buf := make([]byte, 256*1024)

	idx := LcpackIndex{
		Version: lcpackVersion,
		PackID:  packID,
		Tier:    tier,
		Entries: make([]LcpackEntry, 0, len(items)),
	}
	var offset int64
	for _, it := range items {
		cleanRel := strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(it.RelPath, "\\", "/")), "/")
		if cleanRel == "" || strings.HasPrefix(cleanRel, "..") {
			return 0, "", fmt.Errorf("invalid entry path: %q", it.RelPath)
		}
		var n int64
		if it.RawBytes != nil {
			written, werr := mw.Write(it.RawBytes)
			if werr != nil {
				return 0, "", werr
			}
			n = int64(written)
		} else {
			sf, serr := os.Open(it.SrcPath)
			if serr != nil {
				return 0, "", serr
			}
			written, cerr := io.CopyBuffer(mw, sf, buf)
			_ = sf.Close()
			if cerr != nil {
				return 0, "", cerr
			}
			n = written
		}
		idx.Entries = append(idx.Entries, LcpackEntry{
			Path:      cleanRel,
			TargetDir: it.TargetDir,
			Offset:    offset,
			Size:      n,
			PlatOff:   it.PlatOff,
		})
		offset += n
	}

	idxBytes, err := json.Marshal(idx)
	if err != nil {
		return 0, "", err
	}
	if _, err := mw.Write(idxBytes); err != nil {
		return 0, "", err
	}
	var footer [lcpackFooter]byte
	binary.LittleEndian.PutUint64(footer[0:8], uint64(offset))
	binary.LittleEndian.PutUint32(footer[8:12], uint32(len(idxBytes)))
	copy(footer[12:16], lcpackMagic)
	if _, err := mw.Write(footer[:]); err != nil {
		return 0, "", err
	}
	if err := f.Sync(); err != nil {
		return 0, "", err
	}
	totalSize := offset + int64(len(idxBytes)) + lcpackFooter
	return totalSize, hex.EncodeToString(h.Sum(nil)), nil
}

// ReadLcpackIndex reads and validates only the trailing index of a .lcpack file.
func ReadLcpackIndex(packPath string) (*LcpackIndex, error) {
	f, err := os.Open(packPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readLcpackIndexFromFile(f)
}

func readLcpackIndexFromFile(f *os.File) (*LcpackIndex, error) {
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if st.Size() < lcpackFooter {
		return nil, errors.New("lcpack file too small")
	}
	var footer [lcpackFooter]byte
	if _, err := f.ReadAt(footer[:], st.Size()-lcpackFooter); err != nil {
		return nil, err
	}
	if string(footer[12:16]) != lcpackMagic {
		return nil, fmt.Errorf("invalid lcpack magic: %q", string(footer[12:16]))
	}
	idxOff := int64(binary.LittleEndian.Uint64(footer[0:8]))
	idxLen := int64(binary.LittleEndian.Uint32(footer[8:12]))
	if idxOff < 0 || idxLen <= 0 || idxOff+idxLen+lcpackFooter != st.Size() || idxLen > 64<<20 {
		return nil, fmt.Errorf("corrupt lcpack footer (off=%d len=%d size=%d)", idxOff, idxLen, st.Size())
	}
	raw := make([]byte, idxLen)
	if _, err := f.ReadAt(raw, idxOff); err != nil {
		return nil, err
	}
	var idx LcpackIndex
	if err := json.Unmarshal(raw, &idx); err != nil {
		return nil, err
	}
	if idx.Version != lcpackVersion {
		return nil, fmt.Errorf("unsupported lcpack version %d", idx.Version)
	}
	return &idx, nil
}

// VerifyFileSHA256 checks expectedHex against the file's SHA-256 (case-insensitive).
// Empty expectedHex is rejected so manifests cannot silently bypass integrity verification.
func VerifyFileSHA256(filePath, expectedHex string) error {
	expectedHex = strings.TrimSpace(expectedHex)
	if expectedHex == "" {
		return errors.New("sha256 expected hash is empty")
	}
	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	buf := make([]byte, 256*1024)
	if _, err := io.CopyBuffer(h, f, buf); err != nil {
		return err
	}
	got := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(got, expectedHex) {
		return fmt.Errorf("sha256 mismatch: expected %s got %s", expectedHex, got)
	}
	return nil
}

// UnpackLcpack streams all entries of a .lcpack into assetsRoot/<tier_dir>/<entry.Path>.
// When entry.PlatOff >= 0, it patches the 4-byte LE UnityFS m_TargetPlatform in-flight
// to 19 (StandaloneWindows64 for "winr") or 13 (Android for "dgs") with zero recompression.
func UnpackLcpack(packPath, assetsRoot, targetPlat string, onProgress func(int64)) (int, error) {
	f, err := os.Open(packPath)
	if err != nil {
		return 0, err
	}
	defer f.Close()

	idx, err := readLcpackIndexFromFile(f)
	if err != nil {
		return 0, err
	}

	var targetVal uint32 = 13 // Android (dgs)
	if strings.EqualFold(targetPlat, "winr") {
		targetVal = 19 // StandaloneWindows64
	}
	var targetLE [4]byte
	binary.LittleEndian.PutUint32(targetLE[:], targetVal)

	absAssetsRoot, err := filepath.Abs(assetsRoot)
	if err != nil {
		return 0, fmt.Errorf("resolve assets root: %w", err)
	}

	buf := make([]byte, 256*1024)
	dirCache := make(map[string]bool, 128)
	unpacked := 0

	for _, e := range idx.Entries {
		if e.Offset < 0 || e.Size < 0 {
			return unpacked, fmt.Errorf("invalid entry bounds for %q: off=%d size=%d", e.Path, e.Offset, e.Size)
		}
		rawRel := strings.ReplaceAll(e.Path, "\\", "/")
		if strings.Contains(rawRel, "\x00") || strings.Contains(rawRel, ":") {
			return unpacked, fmt.Errorf("unsafe entry path: %q", e.Path)
		}
		for _, seg := range strings.Split(rawRel, "/") {
			if seg == ".." {
				return unpacked, fmt.Errorf("unsafe entry path: %q", e.Path)
			}
		}
		cleanRel := strings.TrimPrefix(path.Clean("/"+rawRel), "/")
		if cleanRel == "" || cleanRel == "." || strings.HasPrefix(cleanRel, "..") || strings.Contains(cleanRel, "/../") {
			return unpacked, fmt.Errorf("unsafe entry path: %q", e.Path)
		}
		subDir := e.TargetDir
		if subDir == "" {
			subDir = idx.Tier
		}
		if subDir == "" {
			subDir = "common"
		}
		switch subDir {
		case "common", "winr", "dgs":
		default:
			return unpacked, fmt.Errorf("unsafe lcpack target_dir/tier: %q", subDir)
		}
		dst := filepath.Join(absAssetsRoot, subDir, filepath.FromSlash(cleanRel))
		absDst, err := filepath.Abs(dst)
		if err != nil {
			return unpacked, fmt.Errorf("resolve unpack destination %q: %w", cleanRel, err)
		}
		rel, err := filepath.Rel(absAssetsRoot, absDst)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			return unpacked, fmt.Errorf("unpack destination escapes assets root: %q", e.Path)
		}
		dst = absDst
		parent := filepath.Dir(dst)
		if !dirCache[parent] {
			if err := os.MkdirAll(parent, 0o755); err != nil {
				return unpacked, err
			}
			dirCache[parent] = true
		}

		outF, err := os.Create(dst)
		if err != nil {
			return unpacked, err
		}

		needPatch := e.PlatOff >= 0 && e.PlatOff+4 <= e.Size
		var pos int64
		var copyErr error
		for pos < e.Size {
			want := int64(len(buf))
			if rem := e.Size - pos; rem < want {
				want = rem
			}
			n, rerr := f.ReadAt(buf[:want], e.Offset+pos)
			if n > 0 {
				chunk := buf[:n]
				if needPatch {
					// Patch any overlapping bytes of [e.PlatOff, e.PlatOff+4) inside [pos, pos+n)
					for k := int64(0); k < 4; k++ {
						off := e.PlatOff + k
						if off >= pos && off < pos+int64(n) {
							chunk[off-pos] = targetLE[k]
						}
					}
				}
				if _, werr := outF.Write(chunk); werr != nil {
					copyErr = werr
					break
				}
				pos += int64(n)
				if onProgress != nil {
					onProgress(int64(n))
				}
			}
			if rerr != nil {
				if rerr == io.EOF && pos >= e.Size {
					break
				}
				copyErr = rerr
				break
			}
		}
		closeErr := outF.Close()
		if copyErr != nil {
			_ = os.Remove(dst)
			return unpacked, fmt.Errorf("unpack %s: %w", cleanRel, copyErr)
		}
		if closeErr != nil {
			return unpacked, closeErr
		}
		unpacked++
	}
	return unpacked, nil
}
