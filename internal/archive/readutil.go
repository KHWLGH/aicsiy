package archive

import (
	"context"
	"fmt"
	"io"
)

const readChunkBytes int64 = 256 << 10

// readBoundedExact reads an archive entry whose uncompressed size may be known in advance.
// When expectedSize > 0, it pre-allocates a single exact-size buffer and reads via chunked
// io.ReadFull (checking ctx.Err() every 256 KiB), eliminating io.ReadAll's ~2x doubling churn
// while still enforcing maxBytes against spoofed headers / zip bombs.
func readBoundedExact(ctx context.Context, r io.Reader, expectedSize, maxBytes int64, innerPath string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if maxBytes > 0 && expectedSize > maxBytes {
		return nil, fmt.Errorf("%w: %s (%d bytes)", ErrEntryTooLarge, innerPath, expectedSize)
	}
	if expectedSize > 0 {
		buf := make([]byte, expectedSize)
		var off int64
		for off < expectedSize {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			end := min(off+readChunkBytes, expectedSize)
			n, err := io.ReadFull(r, buf[off:end])
			off += int64(n)
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				return buf[:off], nil
			}
			if err != nil {
				return nil, err
			}
		}
		// Probe 1 byte past expectedSize to detect truncated headers or spoofed zip-bomb sizes.
		var extra [1]byte
		n, err := io.ReadFull(r, extra[:])
		if err == io.EOF && n == 0 {
			return buf, nil
		}
		if err != nil && err != io.ErrUnexpectedEOF && n == 0 {
			return nil, err
		}
		if n > 0 {
			if maxBytes > 0 && expectedSize+int64(n) > maxBytes {
				return nil, fmt.Errorf("%w: %s", ErrEntryTooLarge, innerPath)
			}
			buf = append(buf, extra[:n]...)
			var remReader io.Reader = r
			if maxBytes > 0 {
				remReader = io.LimitReader(r, maxBytes-int64(len(buf))+1)
			}
			tail, rerr := io.ReadAll(remReader)
			if rerr != nil {
				return nil, rerr
			}
			buf = append(buf, tail...)
			if maxBytes > 0 && int64(len(buf)) > maxBytes {
				return nil, fmt.Errorf("%w: %s", ErrEntryTooLarge, innerPath)
			}
		}
		return buf, nil
	}

	var reader io.Reader = r
	if maxBytes > 0 {
		reader = io.LimitReader(r, maxBytes+1)
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		return nil, err
	}
	if maxBytes > 0 && int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("%w: %s", ErrEntryTooLarge, innerPath)
	}
	return data, nil
}

// readPrefixBounded reads at most maxHeaderBytes from r without failing when the stream is longer.
func readPrefixBounded(ctx context.Context, r io.Reader, expectedSize, maxHeaderBytes int64) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if maxHeaderBytes <= 0 {
		return nil, nil
	}
	limit := maxHeaderBytes
	if expectedSize > 0 && expectedSize < limit {
		limit = expectedSize
	}
	buf := make([]byte, limit)
	var off int64
	for off < limit {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		end := min(off+readChunkBytes, limit)
		n, err := io.ReadFull(r, buf[off:end])
		off += int64(n)
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return buf[:off], nil
		}
		if err != nil {
			return nil, err
		}
	}
	return buf[:off], nil
}
