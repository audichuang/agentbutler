package platform

import (
	"encoding/json"
	"os"
	"testing"
)

func TestTheTestBuildIsKnownByItsName(t *testing.T) {
	b, err := os.ReadFile("../../scripts/macos-e2e/mygo.json")
	if err != nil {
		t.Fatal(err)
	}
	var config struct{ Name string }
	if err := json.Unmarshal(b, &config); err != nil {
		t.Fatal(err)
	}
	if !isTestBuild("/x/Contents/MacOS/" + config.Name) {
		t.Errorf("%q is not taken for the test build", config.Name)
	}
	if isTestBuild("/Applications/AgentButler.app/Contents/MacOS/" + released) {
		t.Error("the released app is taken for the test build")
	}
}
