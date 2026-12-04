package config

import (
	"fmt"
	"strings"
	"testing"

	"github.com/LostAttractor/kaguya/common/consts"
	"github.com/LostAttractor/kaguya/internal/routingabi"
	"github.com/LostAttractor/kaguya/pkg/config_parser"
)

func TestSoMarkFromKaguyaRejectsZero(t *testing.T) {
	sections, err := config_parser.Parse("global { so_mark_from_kaguya: 0 }\nrouting { fallback: direct }")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = New(sections); err == nil || !strings.Contains(err.Error(), "so_mark_from_kaguya must be nonzero") {
		t.Fatalf("zero socket mark: %v", err)
	}
}

func TestSoMarkFromKaguyaDefaults(t *testing.T) {
	conf := parseConfig(t, `
global {}
routing { fallback: direct }
`)
	if conf.Global.SoMarkFromKaguya != 0x100 {
		t.Fatal("omitted socket mark did not use the default")
	}
}

func TestSoMarkFromKaguyaRejectsReservedMark(t *testing.T) {
	for _, mark := range []uint32{consts.TproxyMark, consts.TproxyMark | 0x21, routingabi.DNS_REPLY_MARK} {
		sections, err := config_parser.Parse(fmt.Sprintf(`
global { so_mark_from_kaguya: %#x }
routing { fallback: direct }
`, mark))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = New(sections); err == nil {
			t.Errorf("so_mark_from_kaguya %#x was accepted", mark)
		} else if !strings.Contains(err.Error(), "reserved") {
			t.Errorf("unexpected error for so_mark_from_kaguya %#x: %v", mark, err)
		}
	}
}
