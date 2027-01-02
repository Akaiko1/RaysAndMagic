// Package assets carries the data files a binary reads before, or without,
// the asset directory on disk.
package assets

import _ "embed"

// BalanceYAML is balance.yaml as built: the game reloads the file from the
// asset directory at startup, tools and tests run on this copy.
//
//go:embed balance.yaml
var BalanceYAML []byte

// SkillsYAML is skills.yaml as built: the game reloads the file from the
// asset directory at startup, tools and tests run on this copy.
//
//go:embed skills.yaml
var SkillsYAML []byte

//go:embed dialogue_portraits.yaml
var DialoguePortraitsYAML []byte

//go:embed scoring.yaml
var ScoringYAML []byte
