package fang

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"
)

func TestHelpRowWrapping(t *testing.T) {
	for _, tt := range []struct {
		name string
		cols int
		key  string
		help string
		want string
	}{
		{
			"fits", 28, "--flag", "no change",
			"    --flag    no change",
		},
		{
			"words", 26, "run", "show all the available commands",
			"    run       show all the\n              available\n              commands",
		},
		{
			"explicit breaks", 26, "list", "one two\nthree four five\n\nsix",
			"    list      one two\n              three four\n              five\n\n              six",
		},
		{
			"styled wide text", 24, "\x1b[31m名字\x1b[0m", "\x1b[32m一二三四五六七\x1b[0m",
			"    名字      一二三四五\n              六七",
		},
		{
			"long word", 25, "--url", "abcdefghijklm",
			"    --url     abcdefghijk\n              lm",
		},
		{
			"stacked", 21, "--config-file", "choose the file to read",
			"    --config-file\n      choose the file\n      to read",
		},
		{
			"preserve a key that just fits", 15, "--config-file", "try this",
			"  --config-file\n     try this",
		},
		{
			"no description", 18, "--config-file", "",
			"    --config-file",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			space := calculateSpace([]string{tt.key})
			got := helpRow(tt.key, tt.help, space, tt.cols)
			require.Equal(t, tt.want, ansi.Strip(got))
			require.LessOrEqual(t, lipgloss.Width(got), tt.cols)
			if strings.Contains(tt.help, "\x1b") {
				require.Regexp(t, `\x1b\[(0)?m\n {14}\x1b\[32m`, got)
			}
		})
	}
}

func TestHelpRowNarrowWidths(t *testing.T) {
	const (
		key  = "--unusually-long-option"
		help = "first word\nsecond line with a longword"
	)
	space := calculateSpace([]string{key})
	compact := func(s string) string { return strings.Join(strings.Fields(s), "") }
	for cols := 1; cols <= 80; cols++ {
		got := helpRow(key, help, space, cols)
		require.LessOrEqual(t, lipgloss.Width(got), cols, "width %d: %q", cols, got)
		require.Equal(t, compact(key+help), compact(got), "width %d: %q", cols, got)
	}
}
