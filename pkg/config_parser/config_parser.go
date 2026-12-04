/*
 * SPDX-License-Identifier: AGPL-3.0-only
 * Copyright (c) 2022-2025, daeuniverse Organization <dae@v2raya.org>
 * Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>
 */

package config_parser

import (
	"github.com/antlr4-go/antlr/v4"
	"github.com/LostAttractor/kaguya/pkg/config_parser/internal/kaguya_config"
)

func Parse(in string) (sections []*Section, err error) {
	errorListener := &syntaxErrorListener{DefaultErrorListener: antlr.NewDefaultErrorListener()}
	lexer := kaguya_config.Newkaguya_configLexer(antlr.NewInputStream(in))
	lexer.RemoveErrorListeners()
	lexer.AddErrorListener(errorListener)
	input := antlr.NewCommonTokenStream(lexer, 0)

	parser := kaguya_config.Newkaguya_configParser(input)
	parser.RemoveErrorListeners()
	parser.AddErrorListener(errorListener)
	parser.BuildParseTrees = true
	tree := parser.Start_()
	if errorListener.err != nil {
		return nil, errorListener.err
	}

	decoder := new(decoder)
	sections = decoder.decode(tree)
	if decoder.err != nil {
		return nil, decoder.err
	}
	return sections, nil
}
