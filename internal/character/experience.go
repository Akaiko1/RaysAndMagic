package character

const (
	// XPRequiredPerLevel multiplied by current level gives the LINEAR branch of
	// the XP needed for the next level (see XPStepCost). It alone defines the
	// curve through L12 - the early game is exactly the classic 100 x L.
	XPRequiredPerLevel = 100

	// XPQuadPerLevel is the quadratic branch coefficient of XPStepCost; it
	// takes over from L13 (8 x 13^2 > 100 x 13). Monster XP grows roughly
	// quadratically with a zone's level (~2.2 x L^2: bandit L5 = 55, dust
	// slime L22 = 1000, grandfather clock L30 = 2400), so a purely linear
	// level cost makes kills-per-level FALL as ~1/L - post-20 farming used to
	// run away (~29 level-appropriate kills per level at L5, only ~5 at L30).
	// The L^2 branch holds the pace FLAT at ~15 zone-level kills per level in
	// a 4-hero party (8 / (2.2/4)), L13 through L50.
	// Tuning: 6 -> ~11 kills/level, 10 -> ~18. Totals to REACH a level:
	// L13=7800, L20=22360, L30=71040, L50=326000. Pinned by
	// TestXPStepCostCurve; the pacing note in config.yaml (characters:)
	// mirrors this - keep both in sync.
	XPQuadPerLevel = 8
)

// XPStepCost is the experience required to advance FROM `level` to level+1:
// the classic linear 100 x L early, the quadratic branch from L13 up (see
// XPQuadPerLevel for why). Single source for the level gate and the score
// reconstruction below.
func XPStepCost(level int) int {
	linear := XPRequiredPerLevel * level
	if quad := XPQuadPerLevel * level * level; quad > linear {
		return quad
	}
	return linear
}

// NextLevelXP is the experience the character's next level costs.
func (c *MMCharacter) NextLevelXP() int { return XPStepCost(c.Level) }

// XPSpentToReach sums the step costs from level 1 up to `level` - the XP a
// character has already paid into level-ups (their Experience field holds only
// the remainder toward the next level).
func XPSpentToReach(level int) int {
	spent := 0
	for l := 1; l < level; l++ {
		spent += XPStepCost(l)
	}
	return spent
}
