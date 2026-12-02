//go:build windows

package ui

import (
	"fmt"
	"os"
	"testing"

	native "github.com/egoist/mygo/ui"
	"wintray/internal/i18n"
)

// The footer must identify unversioned builds and honor the release build input.
// WINTRAY_EXPECT_VERSION lets packaging checks verify a different linked version.
func TestNativeFooterBuildVersion(t *testing.T) {
	want := os.Getenv("WINTRAY_EXPECT_VERSION")
	if want == "" {
		want = "dev"
	}
	for _, language := range i18n.LanguageOptions() {
		w := nativeProgramsFixture(0)
		w.settings.Language = language
		tester := native.NewTester(w.nativeView, 1200, 850)
		if !tester.HasText(fmt.Sprintf(i18n.For(language).VersionLabel, want)) {
			t.Fatalf("%s footer does not display build version %q", language, want)
		}
	}
}
