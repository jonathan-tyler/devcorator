package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"unicode"

	"github.com/chzyer/readline"
	"github.com/manifoldco/promptui"
)

// Picker keys have meaning only to the caller. SDK types and workflow state stay in this file.
type pickerChoice struct {
	Key  string
	Text string
}

var errSelectionCancelled = errors.New("selection cancelled")

func terminalText(text string) string {
	return strings.Map(func(character rune) rune {
		if unicode.IsControl(character) {
			return ' '
		}

		return character
	}, text)
}

func pick(label string, choices []pickerChoice) (string, error) {
	if !readline.IsTerminal(int(os.Stdin.Fd())) || !readline.IsTerminal(int(os.Stderr.Fd())) {
		if label == "Select profile" {
			return "", fmt.Errorf("multiple eligible profiles require a terminal; specify --profile DIR")
		}

		return "", fmt.Errorf("multiple launch choices (project configurations or portable) require a terminal; specify --config or --portable and, if needed, --workspace-folder")
	}

	items := make([]string, len(choices))

	for index, choice := range choices {
		items[index] = terminalText(choice.Text)
	}

	prompt := promptui.Select{
		Label: terminalText(label), Items: items, Size: 10,
		Stdin: os.Stdin, Stdout: os.Stderr, HideSelected: true,
	}

	index, _, err := prompt.Run()

	if errors.Is(err, promptui.ErrInterrupt) || errors.Is(err, promptui.ErrEOF) {
		return "", errSelectionCancelled
	}

	if err != nil {
		return "", err
	}

	return choices[index].Key, nil
}
