package common

import (
	"testing"

	"github.com/LostAttractor/kaguya/common/consts"
	"github.com/LostAttractor/kaguya/internal/routingabi"
)

func TestValidateSoMarkFromKaguya(t *testing.T) {
	for _, mark := range []uint32{consts.TproxyMark, consts.TproxyMark | 0x1234, ^uint32(0), routingabi.DNS_REPLY_MARK} {
		if err := ValidateSoMarkFromKaguya(mark); err == nil {
			t.Errorf("ValidateSoMarkFromKaguya(%#x) accepted a reserved mark", mark)
		}
	}
	for _, mark := range []uint32{0, 0x100, 0x2023, routingabi.DNS_REPLY_MARK | 0x100} {
		if err := ValidateSoMarkFromKaguya(mark); err != nil {
			t.Errorf("ValidateSoMarkFromKaguya(%#x) = %v", mark, err)
		}
	}
}
