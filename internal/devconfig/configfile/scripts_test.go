package configfile

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// scriptNames returns just the names of the ordered scripts, for convenient
// assertions.
func scriptNames(scripts []ScriptWithName) []string {
	names := make([]string, 0, len(scripts))
	for _, s := range scripts {
		names = append(names, s.Name)
	}
	return names
}

func TestNullScriptIsInvalid(t *testing.T) {
	_, err := LoadBytes([]byte(`{"shell": {"scripts": {"foo": null}}}`))
	require.ErrorContains(t, err, "cannot have an empty script body in devbox.json: foo")
}

func TestScriptsInOrderPreservesSourceOrder(t *testing.T) {
	config := []byte(`{
		"shell": {
			"scripts": {
				"step-one": "echo one",
				"step-two": "echo two",
				"step-three": "echo three",
				"step-four": "echo four"
			}
		}
	}`)

	cfg, err := LoadBytes(config)
	require.NoError(t, err)

	ordered := cfg.Scripts().InOrder(cfg.ScriptOrder())
	assert.Equal(t,
		[]string{"step-one", "step-two", "step-three", "step-four"},
		scriptNames(ordered),
	)
}

func TestScriptsInOrderFallsBackToAlphabetical(t *testing.T) {
	// When no order is provided (e.g. the config wasn't parsed from a file),
	// the result should be deterministic (alphabetical) rather than random
	// map order.
	scripts := Scripts{
		"build": &script{},
		"test":  &script{},
		"clean": &script{},
	}

	ordered := scripts.InOrder(nil)
	assert.Equal(t, []string{"build", "clean", "test"}, scriptNames(ordered))
}

func TestScriptsInOrderAppendsUnknownScripts(t *testing.T) {
	// Scripts present in the map but missing from the order slice should be
	// appended in alphabetical order, with no duplicates.
	scripts := Scripts{
		"first":  &script{},
		"second": &script{},
		"zeta":   &script{},
		"alpha":  &script{},
	}

	ordered := scripts.InOrder([]string{"first", "second"})
	assert.Equal(t,
		[]string{"first", "second", "alpha", "zeta"},
		scriptNames(ordered),
	)
}

func TestScriptsInOrderDedupesKeepingLastOccurrence(t *testing.T) {
	// When a script name appears more than once in order (e.g. defined in
	// both an included config and the root config), it should appear once, at
	// the position of its last occurrence — matching the merge precedence
	// where the later (root) definition wins.
	scripts := Scripts{
		"shared":      &script{},
		"plugin-only": &script{},
		"root-only":   &script{},
	}

	// Simulates: included config order ["shared", "plugin-only"] followed by
	// root config order ["root-only", "shared"]. "shared" is overridden by
	// root, so it should follow root-only rather than lead.
	order := []string{"shared", "plugin-only", "root-only", "shared"}

	ordered := scripts.InOrder(order)
	assert.Equal(t,
		[]string{"plugin-only", "root-only", "shared"},
		scriptNames(ordered),
	)
}

func TestScriptsInOrderCarriesCommands(t *testing.T) {
	config := []byte(`{
		"shell": {
			"scripts": {
				"greet": ["echo hello", "echo world"]
			}
		}
	}`)

	cfg, err := LoadBytes(config)
	require.NoError(t, err)

	ordered := cfg.Scripts().InOrder(cfg.ScriptOrder())
	require.Len(t, ordered, 1)
	assert.Equal(t, "greet", ordered[0].Name)
	require.NotNil(t, ordered[0].Commands)
	assert.Equal(t, "echo hello\necho world", ordered[0].Commands.String())
}

func TestScriptOrderTopLevelScripts(t *testing.T) {
	config := []byte(`{
		"scripts": {
			"step-one": "echo one",
			"step-two": "echo two",
			"step-three": "echo three"
		}
	}`)

	cfg, err := LoadBytes(config)
	require.NoError(t, err)

	assert.Equal(t,
		[]string{"step-one", "step-two", "step-three"},
		cfg.ScriptOrder(),
	)
	assert.Equal(t,
		[]string{"step-one", "step-two", "step-three"},
		scriptNames(cfg.Scripts().InOrder(cfg.ScriptOrder())),
	)
}

func TestScriptOrderMergesLegacyAndTopLevelScripts(t *testing.T) {
	// Legacy shell.scripts come first, then top-level scripts. A script
	// defined in both places takes the top-level position, matching the
	// precedence in Scripts().
	config := []byte(`{
		"shell": {
			"scripts": {
				"legacy-a": "echo a",
				"shared": "echo legacy",
				"legacy-b": "echo b"
			}
		},
		"scripts": {
			"modern-a": "echo a",
			"shared": "echo modern",
			"modern-b": "echo b"
		}
	}`)

	cfg, err := LoadBytes(config)
	require.NoError(t, err)

	ordered := cfg.Scripts().InOrder(cfg.ScriptOrder())
	assert.Equal(t,
		[]string{"legacy-a", "legacy-b", "modern-a", "shared", "modern-b"},
		scriptNames(ordered),
	)
	assert.Equal(t, []string{"echo modern"}, ordered[3].Commands.Cmds)
}

func TestScriptOrderAfterMigrateShell(t *testing.T) {
	config := []byte(`{
		"shell": {
			"scripts": {
				"zeta": "echo z",
				"alpha": "echo a"
			}
		}
	}`)

	cfg, err := LoadBytes(config)
	require.NoError(t, err)
	cfg.MigrateShell()

	assert.Equal(t, []string{"zeta", "alpha"}, cfg.ScriptOrder())
	assert.Equal(t, []string{"zeta", "alpha"},
		scriptNames(cfg.Scripts().InOrder(cfg.ScriptOrder())))
}
