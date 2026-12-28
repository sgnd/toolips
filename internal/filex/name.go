package filex

import (
	"path"
	"strconv"
	"strings"
)

// SafeName is the name a file that came inside another file as name is
// written under: its
// last part, after a / or a \, with the characters that a file name cannot
// hold on Windows, and control characters, as _. A name that is left empty,
// or is . or .., is "attachment". So no name can reach outside the folder.
func SafeName(name string) string {
	name = path.Base(strings.ReplaceAll(name, `\`, "/"))
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, name)
	name = strings.TrimRight(name, " .")
	if name == "" || name == "." || name == ".." || name == "/" {
		return "attachment"
	}
	return name
}

// UniqueName is name, or name with " (2)", " (3)" and so on before its
// extension, whichever taken does not hold yet (case folded, as on macOS
// and Windows); it adds the name to taken.
func UniqueName(name string, taken map[string]bool) string {
	ext := path.Ext(name)
	if ext == name {
		ext = ""
	}
	stem := strings.TrimSuffix(name, ext)
	cand := name
	for i := 2; taken[strings.ToLower(cand)]; i++ {
		cand = stem + " (" + strconv.Itoa(i) + ")" + ext
	}
	taken[strings.ToLower(cand)] = true
	return cand
}
