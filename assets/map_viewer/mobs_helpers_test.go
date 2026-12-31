package main

import (
	"strings"

	"ugataima/internal/monster"
)

// buildMobInfo renders a monster definition into the page's stat
// lines. Zero-valued optional fields are skipped, so the sheet shows exactly
// what the YAML authors.
func buildMobInfo(key string, def monster.MonsterDefinition) []infoLine {
	return buildMobInfoRuntime(key, def, nil, nil, 0)
}

// mobRowsText reads a sheet as one whitespace-normalized string, the columns of
// a row as "name: value".
func mobRowsText(rows []infoLine) string {
	var b strings.Builder
	for _, row := range rows {
		b.WriteString(row.text)
		if c := row.ability; c != nil && c.value != "" {
			b.WriteString(": " + c.value)
		}
		b.WriteByte(' ')
	}
	return strings.Join(strings.Fields(b.String()), " ")
}
