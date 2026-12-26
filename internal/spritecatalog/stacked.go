package spritecatalog

import "strings"

// stackSeparator joins the names of a stacked sprite; no file name holds it.
const stackSeparator = "/"

// Stacked names the picture two sprites make standing on each other, read as
// one sprite wherever a name is asked for.
func Stacked(upper, lower string) string { return upper + stackSeparator + lower }

// IsStacked reports a name Stacked made.
func IsStacked(name string) bool { return strings.Contains(name, stackSeparator) }

// Sources lists the sprites a name is read from, top to bottom.
func Sources(name string) []string { return strings.Split(name, stackSeparator) }

// IsName reports a sprite's bare file name: no folder, extension or spaces
// around it.
func IsName(name string) bool {
	return name != "" && strings.TrimSpace(name) == name && !strings.ContainsAny(name, "/\\.")
}
