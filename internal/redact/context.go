package redact

import "strings"

type context int

const (
	codeContext context = iota
	envContext
	headerContext
	flagContext
	exportContext
	queryContext
	singleArgContext
	doubleArgContext
	singleCommandContext
	doubleCommandContext
	yamlContext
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

func yamlKey(s string, keyStart int) bool {
	line := s[strings.LastIndexByte(s[:keyStart], '\n')+1 : keyStart]
	line = strings.TrimLeft(line, " \t")
	return line == "" || line == "- "
}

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
