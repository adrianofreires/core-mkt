package paper

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
)

// This file puts pages at the end of a PDF that somebody has signed (EM-111). It writes only after the last byte of the file,
// as the format allows, so the signed document stays inside the new one, byte by byte: whoever cuts the new file at the old
// size has the document with the fingerprint that people signed. It reads only the files that this package draws.

var (
	errPDF    = errors.New("paper: this is not a PDF of this system")
	startRe   = regexp.MustCompile(`startxref\n(\d+)\n%%EOF\s*$`)
	trailerRe = regexp.MustCompile(`trailer\n<<\n/Size (\d+)\n/Root (\d+) 0 R\n/Info (\d+) 0 R\n`)
	refRe     = regexp.MustCompile(`\b(\d+) 0 R\b`)
	kidsRe    = regexp.MustCompile(`/Kids \[([^\]]*)\]`)
	countRe   = regexp.MustCompile(`/Count (\d+)`)
)

// drawn is a PDF of this package, open. The object 1 has the list of its pages.
type drawn struct {
	file             []byte
	xref, root, info int
	// at is where each object starts, by its number.
	at []int
}

func open(file []byte) (d drawn, err error) {
	d.file = file
	start := startRe.FindSubmatch(file)
	if start == nil {
		return d, errPDF
	}
	d.xref, _ = strconv.Atoi(string(start[1]))
	if d.xref <= 0 || d.xref >= len(file) {
		return d, errPDF
	}
	table := file[d.xref:]
	trailer := trailerRe.FindSubmatch(table)
	if trailer == nil {
		return d, errPDF
	}
	size, _ := strconv.Atoi(string(trailer[1]))
	d.root, _ = strconv.Atoi(string(trailer[2]))
	d.info, _ = strconv.Atoi(string(trailer[3]))
	lines := bytes.Split(table, []byte("\n"))
	if string(lines[0]) != "xref" || len(lines) < size+2 {
		return d, errPDF
	}
	d.at = make([]int, size)
	for number := 1; number < size; number++ {
		line := lines[number+2]
		if len(line) < 10 {
			return d, errPDF
		}
		if d.at[number], err = strconv.Atoi(string(line[:10])); err != nil || d.at[number] >= d.xref {
			return d, errPDF
		}
	}

	return d, nil
}

// object returns what is between the lines "N 0 obj" and "endobj".
func (d drawn) object(number int) ([]byte, error) {
	if number < 1 || number >= len(d.at) {
		return nil, errPDF
	}
	head := []byte(strconv.Itoa(number) + " 0 obj\n")
	from := d.at[number]
	if from <= 0 || !bytes.HasPrefix(d.file[from:], head) {
		return nil, errPDF
	}
	from += len(head)
	// It ends where the next one starts, because the bytes of an image may have any word in them.
	to := d.xref
	for _, other := range d.at {
		if other > from && other < to {
			to = other
		}
	}
	body, found := bytes.CutSuffix(bytes.TrimRight(d.file[from:to], "\n"), []byte("endobj"))
	if !found {
		return nil, errPDF
	}

	return body, nil
}

// Append returns signed with the pages of sheet at its end. The first bytes of the answer are signed itself.
func Append(signed, sheet []byte) ([]byte, error) {
	document, err := open(signed)
	if err != nil {
		return nil, err
	}
	more, err := open(sheet)
	if err != nil {
		return nil, err
	}
	list, err := document.object(1)
	if err != nil {
		return nil, err
	}
	added, err := more.object(1)
	if err != nil {
		return nil, err
	}
	kids, count := kidsRe.FindSubmatch(list), countRe.FindSubmatch(list)
	newKids, newCount := kidsRe.FindSubmatch(added), countRe.FindSubmatch(added)
	if kids == nil || count == nil || newKids == nil || newCount == nil {
		return nil, errPDF
	}

	// The objects of the sheet get the numbers after those of the document, except its list of pages.
	first := len(document.at) - 1
	moved := func(text []byte) []byte {
		return refRe.ReplaceAllFunc(text, func(ref []byte) []byte {
			number, _ := strconv.Atoi(string(ref[:bytes.IndexByte(ref, ' ')]))
			if number != 1 {
				number += first
			}

			return []byte(strconv.Itoa(number) + " 0 R")
		})
	}
	old, _ := strconv.Atoi(string(count[1]))
	extra, _ := strconv.Atoi(string(newCount[1]))
	pages := kidsRe.ReplaceAllLiteral(list, slices.Concat([]byte("/Kids ["), kids[1], moved(newKids[1]), []byte("]")))
	pages = countRe.ReplaceAllLiteral(pages, []byte("/Count "+strconv.Itoa(old+extra)))

	out := bytes.NewBuffer(slices.Clone(signed))
	if signed[len(signed)-1] != '\n' {
		out.WriteByte('\n')
	}
	at := map[int]int{}
	write := func(number int, body []byte) {
		at[number] = out.Len()
		fmt.Fprintf(out, "%d 0 obj\n%sendobj\n", number, body)
	}
	write(1, pages)
	for number := 2; number < len(more.at); number++ {
		if number == more.root || number == more.info {
			continue
		}
		body, err := more.object(number)
		if err != nil {
			return nil, err
		}
		words, stream := body, []byte(nil)
		if cut := bytes.Index(body, []byte("stream\n")); cut >= 0 {
			words, stream = body[:cut], body[cut:]
		}
		write(number+first, slices.Concat(moved(words), stream))
	}
	start := out.Len()
	out.WriteString("xref\n0 1\n0000000000 65535 f \n")
	for _, number := range sorted(at) {
		fmt.Fprintf(out, "%d 1\n%010d 00000 n \n", number, at[number])
	}
	fmt.Fprintf(out, "trailer\n<<\n/Size %d\n/Root %d 0 R\n/Info %d 0 R\n/Prev %d\n>>\nstartxref\n%d\n%%%%EOF\n", first+len(more.at), document.root, document.info, document.xref, start)

	return out.Bytes(), nil
}

func sorted(at map[int]int) []int {
	numbers := make([]int, 0, len(at))
	for number := range at {
		numbers = append(numbers, number)
	}
	slices.Sort(numbers)

	return numbers
}
