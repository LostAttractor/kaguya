// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package control

import (
	"fmt"

	"github.com/LostAttractor/kaguya/common"
)

// CheckSocketMark lets reload reject a change before preparing resources. BPF
// preparation repeats this check under the same lifecycle lock before loading.
func (r *Runtime) CheckSocketMark(mark uint32) error {
	r.lifecycle.Lock()
	defer r.lifecycle.Unlock()
	return r.checkSocketMark(mark)
}

func (r *Runtime) checkSocketMark(mark uint32) error {
	if err := common.ValidateSoMarkFromKaguya(mark); err != nil {
		return err
	}
	if len(r.shared) != 0 && r.soMarkFromKaguya != mark {
		return fmt.Errorf("so_mark_from_kaguya (%#x -> %#x) cannot change on reload; restart kaguya to apply it", r.soMarkFromKaguya, mark)
	}
	return nil
}
