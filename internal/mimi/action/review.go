package action

import (
	"fmt"
	"strings"
	"unicode"
)

const (
	// maxReviewBytes bounds what a person is asked to approve. A larger change is
	// refused: nobody can approve what they cannot read.
	maxReviewBytes = 32 * 1024
	contextLines   = 3
	maxDiffCells   = 4_000_000
)

// visible spells out characters that could make text look like something else:
// terminal controls, bidirectional overrides and invisible spaces. The zero
// width (non-)joiners stay, because Persian and other scripts need them.
func visible(line string) string {
	var b strings.Builder
	for _, r := range line {
		switch {
		case r == '\t':
			b.WriteRune(r)
		case unicode.IsControl(r), unicode.Is(unicode.Bidi_Control, r), r == '\u200b', r == '\u2060', r == '\ufeff':
			fmt.Fprintf(&b, "\\u{%04X}", r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

type diffLine struct {
	op   byte // ' ', '-' or '+'
	text string
}

// lines splits text, dropping the carriage returns of a CRLF file.
func lines(text string) []string {
	if text == "" {
		return nil
	}
	out := strings.Split(text, "\n")
	if crlf(text) {
		for i := range out {
			out[i] = strings.TrimSuffix(out[i], "\r")
		}
	}
	return out
}

// crlf reports whether every line of text ends in CRLF.
func crlf(text string) bool {
	n := strings.Count(text, "\n")
	return n > 0 && strings.Count(text, "\r\n") == n
}

// compare is a longest-common-subsequence diff of the part that differs.
func compare(a, b []string) []diffLine {
	start := 0
	for start < len(a) && start < len(b) && a[start] == b[start] {
		start++
	}
	end := 0
	for end < len(a)-start && end < len(b)-start && a[len(a)-1-end] == b[len(b)-1-end] {
		end++
	}
	var out []diffLine
	add := func(op byte, text ...string) {
		for _, t := range text {
			out = append(out, diffLine{op, t})
		}
	}
	add(' ', a[:start]...)
	x, y := a[start:len(a)-end], b[start:len(b)-end]
	if len(x)*len(y) > maxDiffCells {
		add('-', x...)
		add('+', y...)
	} else {
		length := make([][]int, len(x)+1)
		for i := range length {
			length[i] = make([]int, len(y)+1)
		}
		for i := len(x) - 1; i >= 0; i-- {
			for j := len(y) - 1; j >= 0; j-- {
				if x[i] == y[j] {
					length[i][j] = length[i+1][j+1] + 1
				} else {
					length[i][j] = max(length[i+1][j], length[i][j+1])
				}
			}
		}
		i, j := 0, 0
		for i < len(x) || j < len(y) {
			switch {
			case i < len(x) && j < len(y) && x[i] == y[j]:
				add(' ', x[i])
				i, j = i+1, j+1
			case j == len(y) || i < len(x) && length[i+1][j] >= length[i][j+1]:
				add('-', x[i])
				i++
			default:
				add('+', y[j])
				j++
			}
		}
	}
	add(' ', a[len(a)-end:]...)
	return out
}

// unifiedDiff renders the change for review, with the counts of changed lines.
func unifiedDiff(path, before, after string) (string, int, int) {
	all := compare(lines(before), lines(after))
	added, removed := 0, 0
	keep := make([]bool, len(all))
	for i, line := range all {
		if line.op == ' ' {
			continue
		}
		if line.op == '+' {
			added++
		} else {
			removed++
		}
		for j := max(0, i-contextLines); j <= min(len(all)-1, i+contextLines); j++ {
			keep[j] = true
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "--- %s\n+++ %s\n", visible(path), visible(path))
	if added+removed == 0 {
		b.WriteString("(only line endings differ)\n")
	}
	oldLine, newLine := 1, 1
	for i, line := range all {
		if keep[i] {
			if i == 0 || !keep[i-1] {
				fmt.Fprintf(&b, "@@ -%d +%d @@\n", oldLine, newLine)
			}
			b.WriteByte(line.op)
			b.WriteString(visible(line.text) + "\n")
		}
		if line.op != '+' {
			oldLine++
		}
		if line.op != '-' {
			newLine++
		}
	}
	return b.String(), added, removed
}
