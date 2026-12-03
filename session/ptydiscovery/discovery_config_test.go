package ptydiscovery

import "testing"

func TestPTYDiscoveryConfig_should_DiscoverExternal_When_ModeIsExtendedOrFullOrFlagSet(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		cfg  PTYDiscoveryConfig
		want bool
	}{
		{"managed default", DefaultPTYDiscoveryConfig(), false},
		{"managed with flag", PTYDiscoveryConfig{Mode: DiscoveryModeManaged, DiscoverExternal: true}, true},
		{"extended", PTYDiscoveryConfig{Mode: DiscoveryModeExtended}, true},
		{"full", PTYDiscoveryConfig{Mode: DiscoveryModeFull}, true},
	}
	for _, c := range cases {
		if got := c.cfg.ShouldDiscoverExternal(); got != c.want {
			t.Errorf("%s: ShouldDiscoverExternal() = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestPTYDiscoveryConfig_should_AttachExternal_OnlyInFullModeWhenAllowed(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		cfg  PTYDiscoveryConfig
		want bool
	}{
		{"full and allowed", PTYDiscoveryConfig{Mode: DiscoveryModeFull, AllowExternalAttach: true}, true},
		{"full not allowed", PTYDiscoveryConfig{Mode: DiscoveryModeFull}, false},
		{"extended and allowed", PTYDiscoveryConfig{Mode: DiscoveryModeExtended, AllowExternalAttach: true}, false},
	}
	for _, c := range cases {
		if got := c.cfg.CanAttachExternal(); got != c.want {
			t.Errorf("%s: CanAttachExternal() = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestDiscoveryMode_should_RenderName(t *testing.T) {
	t.Parallel()
	for mode, want := range map[DiscoveryMode]string{
		DiscoveryModeManaged: "managed", DiscoveryModeExtended: "extended", DiscoveryModeFull: "full", DiscoveryMode(99): "unknown",
	} {
		if got := mode.String(); got != want {
			t.Errorf("DiscoveryMode(%d).String() = %q, want %q", int(mode), got, want)
		}
	}
}
