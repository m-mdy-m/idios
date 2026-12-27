package workspace

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// rtfState is the parser state of one open group.
const maxRTFGroupDepth = 1024

type rtfState struct {
	ignored bool
	uc      int
	pending int
}

// rtfDestinations are groups that carry metadata or embedded objects, not text.
var rtfDestinations = map[string]bool{
	"fonttbl": true, "colortbl": true, "stylesheet": true, "info": true,
	"pict": true, "object": true, "header": true, "headerl": true, "headerr": true, "headerf": true,
	"footer": true, "footerl": true, "footerr": true, "footerf": true,
	"footnote": true, "annotation": true, "listtable": true, "listoverridetable": true,
	"rsidtbl": true, "generator": true, "themedata": true, "colorschememapping": true,
	"latentstyles": true, "datastore": true, "xmlnstbl": true, "mhtmltag": true,
	"filetbl": true, "revtbl": true,
}

func extractRTF(content string) (string, bool) {
	s := strings.TrimLeft(strings.TrimPrefix(content, "\ufeff"), " \t\r\n")
	if len(s) < 6 || s[0] != '{' || s[1] != '\\' || !strings.HasPrefix(s[2:], "rtf") || s[5] < '0' || s[5] > '9' {
		return "", false
	}
	stack := []rtfState{{uc: 1}}
	var out strings.Builder
	writeText := func(r rune) {
		cur := &stack[len(stack)-1]
		if cur.ignored {
			return
		}
		if cur.pending > 0 {
			cur.pending--
			return
		}
		out.WriteRune(r)
	}
	writeControl := func(r rune) {
		cur := &stack[len(stack)-1]
		if cur.ignored {
			return
		}
		cur.pending = 0
		out.WriteRune(r)
	}
	for i := 0; i < len(s); {
		switch c := s[i]; c {
		case '{':
			if len(stack) >= maxRTFGroupDepth+1 {
				return "", false
			}
			cur := stack[len(stack)-1]
			cur.pending = 0
			stack = append(stack, rtfState{ignored: cur.ignored, uc: cur.uc})
			i++
		case '}':
			if len(stack) == 1 {
				return "", false
			}
			stack = stack[:len(stack)-1]
			i++
		case '\\':
			i++
			if i >= len(s) {
				return "", false
			}
			switch token := s[i]; {
			case token == '\'':
				if i+2 >= len(s) {
					return "", false
				}
				hi, okHi := hexNibble(s[i+1])
				lo, okLo := hexNibble(s[i+2])
				if !okHi || !okLo {
					return "", false
				}
				writeText(cp1252Rune(byte(hi<<4 | lo)))
				i += 3
			case token == '*':
				cur := &stack[len(stack)-1]
				cur.ignored = true
				cur.pending = 0
				i++
			case token == '\\' || token == '{' || token == '}':
				writeText(rune(token))
				i++
			case token == '~':
				writeText(' ')
				i++
			case token == '_':
				writeText('-')
				i++
			case token == '-':
				i++
			case token == '\r' || token == '\n':
				if token == '\r' && i+1 < len(s) && s[i+1] == '\n' {
					i++
				}
				i++
			case isASCIILetter(token):
				start := i
				for i < len(s) && isASCIILetter(s[i]) {
					i++
				}
				word := s[start:i]
				paramStart := i
				if i < len(s) && s[i] == '-' {
					i++
				}
				digits := i
				for i < len(s) && s[i] >= '0' && s[i] <= '9' {
					i++
				}
				hasParam := i > digits
				param := 0
				if hasParam {
					param, _ = strconv.Atoi(s[paramStart:i])
				} else {
					i = paramStart
				}
				if i < len(s) && s[i] == ' ' {
					i++
				}
				cur := &stack[len(stack)-1]
				if rtfDestinations[word] {
					cur.ignored = true
					cur.pending = 0
					continue
				}
				if cur.ignored {
					if word == "bin" && hasParam && param > 0 {
						if param > len(s)-i {
							return "", false
						}
						i += param
					}
					continue
				}
				switch word {
				case "par", "line", "sect", "page", "row":
					writeControl('\n')
				case "tab", "cell":
					writeControl('\t')
				case "uc":
					if hasParam {
						cur.uc = max(0, param)
					}
				case "u":
					if hasParam {
						for param < 0 {
							param += 65536
						}
						if r := rune(param); utf8.ValidRune(r) {
							cur.pending = 0
							if !cur.ignored {
								out.WriteRune(r)
							}
							cur.pending = cur.uc
						}
					}
				case "bin":
					if hasParam && param > 0 {
						if param > len(s)-i {
							return "", false
						}
						i += param
					}
				case "emdash":
					writeControl('—')
				case "endash":
					writeControl('–')
				case "bullet":
					writeControl('•')
				case "lquote":
					writeControl('‘')
				case "rquote":
					writeControl('’')
				case "ldblquote":
					writeControl('“')
				case "rdblquote":
					writeControl('”')
				default:
					cur.pending = 0
				}
			default:
				i++
			}
		case '\r':
			i++
			if i < len(s) && s[i] == '\n' {
				i++
			}
		case '\n':
			i++
		default:
			r, size := utf8.DecodeRuneInString(s[i:])
			if r == utf8.RuneError && size == 1 {
				return "", false
			}
			writeText(r)
			i += size
		}
	}
	if len(stack) != 1 {
		return "", false
	}
	lines := strings.Split(out.String(), "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " \t")
	}
	text := strings.TrimSpace(strings.Join(lines, "\n"))
	for strings.Contains(text, "\n\n\n") {
		text = strings.ReplaceAll(text, "\n\n\n", "\n\n")
	}
	return text, true
}

func isASCIILetter(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

func hexNibble(b byte) (byte, bool) {
	switch {
	case b >= '0' && b <= '9':
		return b - '0', true
	case b >= 'a' && b <= 'f':
		return b - 'a' + 10, true
	case b >= 'A' && b <= 'F':
		return b - 'A' + 10, true
	default:
		return 0, false
	}
}

// cp1252Rune decodes the single-byte escapes common in RTF text.
func cp1252Rune(b byte) rune {
	if b < 0x80 || b > 0x9f {
		return rune(b)
	}
	switch b {
	case 0x80:
		return '€'
	case 0x82:
		return '‚'
	case 0x83:
		return 'ƒ'
	case 0x84:
		return '„'
	case 0x85:
		return '…'
	case 0x86:
		return '†'
	case 0x87:
		return '‡'
	case 0x88:
		return 'ˆ'
	case 0x89:
		return '‰'
	case 0x8a:
		return 'Š'
	case 0x8b:
		return '‹'
	case 0x8c:
		return 'Œ'
	case 0x8e:
		return 'Ž'
	case 0x91:
		return '‘'
	case 0x92:
		return '’'
	case 0x93:
		return '“'
	case 0x94:
		return '”'
	case 0x95:
		return '•'
	case 0x96:
		return '–'
	case 0x97:
		return '—'
	case 0x98:
		return '˜'
	case 0x99:
		return '™'
	case 0x9a:
		return 'š'
	case 0x9b:
		return '›'
	case 0x9c:
		return 'œ'
	case 0x9e:
		return 'ž'
	case 0x9f:
		return 'Ÿ'
	default:
		return rune(b)
	}
}
