// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package surge

import (
	"context"

	"github.com/LostAttractor/kaguya/component/plugin/codec"
	"github.com/LostAttractor/kaguya/pkg/membuffer"
)

func decodeBodyView(ctx context.Context, view *membuffer.View, encoding string, limit int64) (*membuffer.View, error) {
	c, err := codec.New(ctx, view.Budget(), codec.Limits{Wire: limit, Decoded: limit})
	if err != nil {
		view.Close()
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		view.Close()
		return nil, err
	}
	if len(view.Bytes()) == 0 {
		encoding = ""
	}
	return c.HTTPView(view, encoding)
}
