package sandboxops

import (
	"errors"
	"testing"

	"github.com/cocofhu/grasp/internal/lang"
	"github.com/cocofhu/grasp/internal/modelrouting"
)

func TestReconnectConfigHomeFailsWithoutSettingsOverlay(t *testing.T) {
	unavailable := errors.New("model credential unavailable")
	request := ReconnectRequest{
		Agent:         LaunchAgent{Backend: modelrouting.BackendCodeBuddy},
		Language:      func() lang.Tag { return lang.EN },
		WorkDir:       func() string { return "" },
		SharedWorkDir: func() string { return "" },
		Settings:      func() (map[string]any, error) { return nil, unavailable },
	}
	if home, err := request.BuildConfigHome(nil); !errors.Is(err, unavailable) || home != "" {
		t.Fatalf("BuildConfigHome = %q, %v; want the overlay error and no directory", home, err)
	}
}

func TestConfigHomeSettingsOnlyForCodeBuddy(t *testing.T) {
	settings, err := Launcher{}.ConfigHomeSettings(LaunchAgent{Backend: modelrouting.BackendCursor}, "agent")
	if err != nil || len(settings) != 0 {
		t.Fatalf("ConfigHomeSettings(cursor) = %v, %v; want no overlay", settings, err)
	}
	if _, err := (Launcher{}).ConfigHomeSettings(LaunchAgent{Backend: "unknown"}, "agent"); err == nil {
		t.Fatal("ConfigHomeSettings accepted an unknown backend")
	}
}
