package pages

import (
	"strings"
	"testing"

	"github.com/qier222/YesPlayMusic/mygo/internal/app/plugins"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/l10n"
)

func TestPluginUpdateSummaryShowsPartialResults(t *testing.T) {
	report := &plugins.UpdateReport{Current: 3, Updated: []string{"Alpha", "Bravo"}, Failed: []string{"Charlie"}, Review: []string{"Delta"}, Playing: []string{"Echo"}, Unsupported: []string{"Foxtrot"}}
	before := l10n.Current()
	defer l10n.Set(before)
	for _, locale := range []string{"zh", "en", "de"} {
		l10n.Set(locale)
		summary := pluginUpdateSummary(report)
		for _, value := range []string{"Alpha", "Bravo", "Charlie", "Delta", "Echo", "Foxtrot", "3"} {
			if !strings.Contains(summary, value) {
				t.Errorf("%s: missing %q in %q", locale, value, summary)
			}
		}
		if strings.Contains(summary, "{") {
			t.Errorf("unformatted summary: %q", summary)
		}
	}
}
