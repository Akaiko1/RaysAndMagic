package config

import "testing"

// A trap's icon is named after its key: the icon frame and its element colour
// resolve the trap from the icon name.
func TestTrapIconFollowsKey(t *testing.T) {
	for _, tc := range []struct {
		icon  string
		valid bool
	}{
		{"icon_trap_spike", true},
		{"", false},
		{"spike", false},
		{"icon_spike", false},
		{"icon_trap_other", false},
	} {
		cfg := &TrapSystemConfig{Traps: map[string]*TrapDefinitionConfig{"spike": {
			Name: "Spike", Icon: tc.icon, Element: "fire",
			Level: 1, SPCost: 1, CooldownSeconds: 1, LifetimeSeconds: 1, DamageBase: 1,
		}}}
		if err := validateTrapConfig(cfg); (err == nil) != tc.valid {
			t.Errorf("icon %q: want valid=%t, got %v", tc.icon, tc.valid, err)
		}
	}
}
