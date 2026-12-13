package theme

type Kind string

const (
	KindColor  Kind = "color"
	KindLength Kind = "length"
	KindNumber Kind = "number"
	KindShadow Kind = "shadow"
	KindFont   Kind = "font"
	KindEase   Kind = "ease"
	KindTime   Kind = "time"
)

type Token struct {
	Name string
	Kind Kind
}

// settingsOwnedTokens are declared in tokens.css but belong to a setting with
// its own control, not to a theme: letting a theme carry them would give two
// owners to one value and make the last writer win at random.
// The density factors belong to the density choice (frontend stores/ui.ts) and scale the theme's
// spaces and page edge; they are not declared in tokens.css.
var settingsOwnedTokens = []string{"--ui-scale", "--density-space", "--density-page"}

// numberRanges bounds the number tokens that are a share: a value outside is
// refused like any value of the wrong kind, never clamped behind the user.
var numberRanges = map[string][2]float64{
	"--ambient-dim": {0, 1},
}

var allowedTokens = []Token{
	{"--bg", KindColor},
	{"--bg-sidebar", KindColor},
	{"--island-fill", KindColor},
	{"--surface", KindColor},
	{"--surface-2", KindColor},
	{"--surface-3", KindColor},
	{"--surface-4", KindColor},
	{"--border", KindColor},
	{"--border-strong", KindColor},
	{"--hover", KindColor},
	{"--hover-strong", KindColor},
	{"--text", KindColor},
	{"--text-2", KindColor},
	{"--text-3", KindColor},
	{"--accent", KindColor},
	{"--accent-hover", KindColor},
	{"--accent-subtle", KindColor},
	{"--accent-text", KindColor},
	{"--accent-ring", KindColor},
	{"--accent-bright", KindColor},
	{"--success", KindColor},
	{"--success-subtle", KindColor},
	{"--warning", KindColor},
	{"--warning-subtle", KindColor},
	{"--danger", KindColor},
	{"--danger-subtle", KindColor},
	{"--radius-xs", KindLength},
	{"--radius-sm", KindLength},
	{"--radius-md", KindLength},
	{"--radius-lg", KindLength},
	{"--radius-xl", KindLength},
	{"--radius-control", KindLength},
	{"--cut", KindLength},
	{"--space-1", KindLength},
	{"--space-2", KindLength},
	{"--space-3", KindLength},
	{"--space-4", KindLength},
	{"--space-5", KindLength},
	{"--space-6", KindLength},
	{"--space-8", KindLength},
	{"--space-10", KindLength},
	{"--space-12", KindLength},
	{"--page-x", KindLength},
	{"--page-max", KindLength},
	{"--prose-max", KindLength},
	{"--sidebar-w", KindLength},
	{"--island-gap", KindLength},
	{"--topbar-h", KindLength},
	{"--font-xs", KindLength},
	{"--font-sm", KindLength},
	{"--font-md", KindLength},
	{"--font-lg", KindLength},
	{"--font-xl", KindLength},
	{"--font-title", KindLength},
	{"--font-hero", KindLength},
	{"--tracking-title", KindLength},
	{"--tracking-heading", KindLength},
	{"--control-sm", KindLength},
	{"--control-md", KindLength},
	{"--control-lg", KindLength},
	{"--font-sans", KindFont},
	{"--font-mono", KindFont},
	{"--ease", KindEase},
	{"--ease-spring", KindEase},
	{"--dur", KindTime},
	{"--dur-fast", KindTime},
	{"--dur-panel", KindTime},
	{"--dur-slow", KindTime},
	{"--motion-backdrop", KindTime},
	{"--ambient-dim", KindNumber},
	{"--scrim-copy", KindColor},
	{"--copy-fade-x", KindLength},
	{"--copy-fade-y", KindLength},
	{"--shadow-pop", KindShadow},
	{"--shadow-modal", KindShadow},
	{"--shadow-lift", KindShadow},
}

var allowedTokenSet = func() map[string]Kind {
	m := make(map[string]Kind, len(allowedTokens))
	for _, tok := range allowedTokens {
		m[tok.Name] = tok.Kind
	}
	return m
}()

func isSettingsOwned(name string) bool {
	for _, owned := range settingsOwnedTokens {
		if name == owned {
			return true
		}
	}
	return false
}
