package redact

import "strings"

// context is where an assignment appears. It decides whether a bare value
// that reads like code (an identifier or member path, digits included) is
// data, and how far the value extends. Only these explicit forms count as
// data; a value's shape alone never overrides a code reading.
type context int

const (
	codeContext          context = iota
	envContext                   // TOKEN= : an uppercase env name
	headerContext                // x-api-key: : a hyphenated header key
	flagContext                  // --token=
	exportContext                // export token=
	queryContext                 // ?token= or &access_token= in a URL
	singleArgContext             // 'token=… : a single-quoted shell argument
	doubleArgContext             // "token=… : a double-quoted shell argument
	singleCommandContext         // env assignment at the start of sh -c '...'
	doubleCommandContext         // env assignment at the start of sh -c "..."
	yamlContext                  // key: at the start of a line (see data)
)

func contextOf(s string, keyStart int, key, sep string, outer *quotedAssignment) context {
	if outer != nil && sep == "=" {
		if outer.command {
			if keyStart == outer.start+1 && envName(key) {
				if s[outer.start] == '\'' {
					return singleCommandContext
				}
				return doubleCommandContext
			}
		} else if keyStart == outer.start+1 || s[keyStart-1] == '&' || s[keyStart-1] == '?' {
			if s[outer.start] == '\'' {
				return singleArgContext
			}
			return doubleArgContext
		}
	}
	if keyStart > 0 {
		switch s[keyStart-1] {
		case '?', '&':
			return queryContext
		}
	}
	if sep == ":" && yamlKey(s, keyStart) {
		return yamlContext
	}
	if strings.Contains(key, "-") {
		return headerContext
	}
	if envName(key) {
		return envContext
	}
	before := strings.TrimRight(s[:keyStart], " \t")
	if strings.HasSuffix(before, "--") {
		return flagContext
	}
	if at := len(before) - len("export"); strings.HasSuffix(before, "export") && (at == 0 || strings.ContainsRune(" \t\r\n", rune(before[at-1]))) {
		return exportContext
	}
	return codeContext
}

// data reports whether a code-like value in this context is data. A YAML
// mapping value must also be undotted and end its line, which tells it apart
// from an entry of a code literal such as `token: config.value,`.
func (c context) data(s, value string, end int) bool {
	switch c {
	case codeContext:
		return false
	case yamlContext:
		return !strings.Contains(value, ".") && lineEndsAfter(s, end)
	}
	return true
}

func envName(key string) bool {
	for _, b := range []byte(key) {
		if !(b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '_') {
			return false
		}
	}
	return true
}

// yamlKey: only indentation, optionally a list dash, precedes the key on its line.
func yamlKey(s string, keyStart int) bool {
	line := s[strings.LastIndexByte(s[:keyStart], '\n')+1 : keyStart]
	line = strings.TrimLeft(line, " \t")
	return line == "" || line == "- "
}

// quotedAssignment retains the outer boundary when an assignment follows an
// ordinary field inside the same argument. URL strings are not field arguments.
type quotedAssignment struct {
	start, end int
	command    bool
}

func quotedAssignments(s string) []quotedAssignment {
	var out []quotedAssignment
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' {
			i++
			continue
		}
		if s[i] != '\'' && s[i] != '"' {
			continue
		}
		end, ok := quotedTailEnd(s, i+1, s[i])
		if !ok {
			continue
		}
		content := s[i+1 : end-1]
		loc := assignmentKey.FindStringSubmatchIndex(content)
		if loc != nil && loc[2] == 0 && strings.Trim(content[loc[3]:loc[1]], " \t") == "=" {
			out = append(out, quotedAssignment{start: i, end: end, command: shellCommandPrefix(s[:i])})
		}
		i = end - 1
	}
	return out
}

// Only an explicit shell command option justifies treating whitespace inside
// quotes as a word boundary. Uppercase field names alone supply no such evidence.
func shellCommandPrefix(prefix string) bool {
	line := prefix[strings.LastIndexByte(prefix, '\n')+1:]
	words := strings.Fields(line)
	if len(words) < 2 {
		return false
	}
	shell, option := words[len(words)-2], words[len(words)-1]
	shell = shell[strings.LastIndexByte(shell, '/')+1:]
	switch shell {
	case "sh", "bash", "dash", "zsh", "ksh":
	default:
		return false
	}
	if len(option) < 2 || option[0] != '-' {
		return false
	}
	flags := option[1:]
	return strings.ContainsRune(flags, 'c') && strings.Trim(flags, "cil") == ""
}

func (c context) argumentQuote() byte {
	switch c {
	case singleArgContext, singleCommandContext:
		return '\''
	case doubleArgContext, doubleCommandContext:
		return '"'
	}
	return 0
}
