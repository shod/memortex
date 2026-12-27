package claudecode

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
)

// maxLineBytes is the longest line the reader hands out (research R13).
// It is a variable only so a test can lower it.
var maxLineBytes = 32 << 20

// openFile opens a session file for reading. It is a variable only so a test can
// count the reads.
var openFile = os.Open

// readLines reads the complete lines of the file at path, starting at the
// byte offset from. For each line it calls fn with the line without the
// trailing "\n" and "\r", the offset of its first byte and the offset right
// after its "\n". The slice is valid only during the call.
//
// A line longer than maxLineBytes is skipped: fn gets a nil line (the caller
// counts it as a parse error) and the read moves past it. An incomplete last line
// (no "\n") is not passed on; the returned offset stays before it. The
// returned offset is the position right after the last "\n" that was read.
// If fn returns an error, the read stops and next is the end of the last line
// that fn accepted.
//
// Errors never carry line content. The file is opened read-only.
func readLines(path string, from int64, fn func(line []byte, start, end int64) error) (next int64, err error) {
	f, err := openFile(path)
	if err != nil {
		return from, fmt.Errorf("reader: open: %w", withClass(classOpen, err))
	}
	defer func() { _ = f.Close() }()
	if _, err = f.Seek(from, io.SeekStart); err != nil {
		return from, fmt.Errorf("reader: seek: %w", withClass(classRead, err))
	}

	r := bufio.NewReaderSize(f, 64*1024)
	next = from
	var (
		buf     []byte // grows for lines longer than the reader buffer
		tooLong bool
		size    int64 // bytes of the current line, without "\n"
	)
	for {
		chunk, rerr := r.ReadSlice('\n')
		size += int64(len(chunk))
		complete := len(chunk) > 0 && chunk[len(chunk)-1] == '\n'
		body := chunk
		if complete {
			size--
			body = chunk[:len(chunk)-1]
		}
		if !tooLong {
			if size > int64(maxLineBytes) {
				tooLong = true
				buf = nil
			} else {
				buf = append(buf, body...)
			}
		}
		switch {
		case rerr == nil:
			end := next + size + 1
			var line []byte
			if !tooLong {
				line = bytes.TrimSuffix(buf, []byte("\r"))
				if line == nil {
					line = []byte{}
				}
			}
			if cerr := fn(line, next, end); cerr != nil {
				return next, cerr
			}
			next = end
			buf, tooLong, size = buf[:0], false, 0
		case errors.Is(rerr, bufio.ErrBufferFull):
			// The line continues; keep reading.
		case errors.Is(rerr, io.EOF):
			return next, nil // incomplete last line stays unread
		default:
			return next, fmt.Errorf("reader: read: %w", withClass(classRead, rerr))
		}
	}
}
