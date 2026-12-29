package character

// ReactiveCombatState belongs to one hero, including while benched or saved.
// ActorID is stable through death and revival; combat charges have no timers.
type ReactiveCombatState struct {
	DodgeCharges   int    `json:"dodge_charges,omitempty"`
	Shell          int    `json:"shell,omitempty"`
	LastAttackerID string `json:"last_attacker_id,omitempty"`
	RepeatedHits   int    `json:"repeated_hits,omitempty"`
}

// ClearReactiveCombat ends the charge protection of a hero who falls: the
// reactive charges, a Circulation Shield ward and a Ghost Form.
func (c *MMCharacter) ClearReactiveCombat() {
	c.ReactiveCombat = ReactiveCombatState{}
	c.RareClass.Ward = WardPool{}
	c.RareClass.GhostForm.End()
}
