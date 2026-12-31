package storage

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"
)

// Antivirus asks a ClamAV that runs beside the application (clamd, over TCP).
type Antivirus struct {
	// Address is such as clamav:3310.
	Address string
}

// Verdict is what the antivirus says about a file.
type Verdict int

// Unsure is for a file that it could not read to the end, such as an archive with too many files.
const (
	Clean Verdict = iota
	Infected
	Unsure
)

const (
	// silence is how long it may take to answer after the last piece.
	silence = 5 * time.Minute
	piece   = 1 << 16
)

func (a *Antivirus) dial(ctx context.Context) (net.Conn, error) {
	conn, err := (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "tcp", a.Address)
	if err != nil {
		return nil, fmt.Errorf("storage: the antivirus does not answer: %w", err)
	}

	return conn, nil
}

func (a *Antivirus) read(conn net.Conn) (string, error) {
	if err := conn.SetReadDeadline(time.Now().Add(silence)); err != nil {
		return "", err
	}
	said, err := bufio.NewReader(io.LimitReader(conn, 4096)).ReadString(0)
	if err != nil {
		return "", fmt.Errorf("storage: the antivirus stopped: %w", err)
	}

	return strings.TrimRight(said, "\x00"), nil
}

// Version returns the version of the antivirus and of what it knows, such as "ClamAV 1.4.3/27800/Mon Dec 28 ...".
func (a *Antivirus) Version(ctx context.Context) (string, error) {
	conn, err := a.dial(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = conn.Close() }()
	defer context.AfterFunc(ctx, func() { _ = conn.Close() })()
	if _, err := conn.Write([]byte("zVERSION\x00")); err != nil {
		return "", err
	}

	return a.read(conn)
}

// ListDate reads in the answer of Version when its list of viruses was made. False means that it does not say.
func ListDate(version string) (time.Time, bool) {
	parts := strings.SplitN(version, "/", 3)
	if len(parts) < 3 {
		return time.Time{}, false
	}
	made, err := time.Parse(time.ANSIC, strings.TrimSpace(parts[2]))

	return made, err == nil
}

// Scan sends a file in pieces and returns the verdict. An error says nothing about the file.
func (a *Antivirus) Scan(ctx context.Context, file io.Reader) (Verdict, error) {
	conn, err := a.dial(ctx)
	if err != nil {
		return Unsure, err
	}
	defer func() { _ = conn.Close() }()
	defer context.AfterFunc(ctx, func() { _ = conn.Close() })()

	if _, err := conn.Write([]byte("zINSTREAM\x00")); err != nil {
		return Unsure, err
	}
	buffer := make([]byte, 4+piece)
	for {
		n, err := io.ReadFull(file, buffer[4:])
		ended := errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
		if err != nil && !ended {
			return Unsure, fmt.Errorf("storage: read the file for the antivirus: %w", err)
		}
		if n > 0 {
			binary.BigEndian.PutUint32(buffer, uint32(n))
			if err := conn.SetWriteDeadline(time.Now().Add(silence)); err != nil {
				return Unsure, err
			}
			if _, err := conn.Write(buffer[:4+n]); err != nil {
				// It stops in the middle of one larger than its limit, and says so.
				if said, readErr := a.read(conn); readErr == nil {
					return verdictOf(said)
				}

				return Unsure, fmt.Errorf("storage: send to the antivirus: %w", err)
			}
		}
		if ended {
			break
		}
	}
	if _, err := conn.Write([]byte{0, 0, 0, 0}); err != nil {
		return Unsure, err
	}
	said, err := a.read(conn)
	if err != nil {
		return Unsure, err
	}

	return verdictOf(said)
}

func verdictOf(said string) (Verdict, error) {
	switch {
	case said == "stream: OK":
		return Clean, nil
	case strings.Contains(said, "Heuristics.Limits.Exceeded"), strings.Contains(said, "size limit exceeded"):
		return Unsure, nil
	case strings.HasSuffix(said, " FOUND"):
		return Infected, nil
	}

	return Unsure, fmt.Errorf("storage: the antivirus answered %q", said)
}
