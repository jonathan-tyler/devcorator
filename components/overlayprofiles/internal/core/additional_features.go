package core

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"reflect"
	"strings"
)

// CombineFeatures preserves native reference identities and rejects ambiguous additional options.
func CombineFeatures(objects ...map[string]json.RawMessage) (map[string]json.RawMessage, error) {
	combined := map[string]json.RawMessage{}

	for _, object := range objects {
		for reference, raw := range object {
			if reference == "" || !json.Valid(raw) {
				return nil, fmt.Errorf("additional Features require nonempty references and native options")
			}

			if previous, present := combined[reference]; present && !EqualOptions(previous, raw) {
				return nil, fmt.Errorf("conflicting additional Feature options for %q", reference)
			}

			combined[reference] = raw
		}
	}

	return combined, nil
}

func EqualOptions(left, right json.RawMessage) bool {
	var a, b any
	leftDecoder := json.NewDecoder(bytes.NewReader(left))
	rightDecoder := json.NewDecoder(bytes.NewReader(right))

	leftDecoder.UseNumber()
	rightDecoder.UseNumber()

	if leftDecoder.Decode(&a) != nil || rightDecoder.Decode(&b) != nil {
		return false
	}

	return reflect.DeepEqual(normalizeOptionNumbers(a), normalizeOptionNumbers(b))
}

// Normalize only comparison values; forwarded options retain their original raw JSON.
func normalizeOptionNumbers(value any) any {
	switch value := value.(type) {
	case map[string]any:
		for key, child := range value {
			value[key] = normalizeOptionNumbers(child)
		}
	case []any:
		for index, child := range value {
			value[index] = normalizeOptionNumbers(child)
		}
	case json.Number:
		return canonicalOptionNumber(value)
	}

	return value
}

func canonicalOptionNumber(number json.Number) json.Number {
	text := string(number)
	sign := ""

	if strings.HasPrefix(text, "-") {
		sign, text = "-", text[1:]
	}

	mantissa, power, hasPower := strings.Cut(strings.ToLower(text), "e")
	exponent := new(big.Int)

	if hasPower {
		exponent.SetString(power, 10)
	}

	integer, fraction, _ := strings.Cut(mantissa, ".")
	digits := strings.TrimLeft(integer+fraction, "0")
	coefficient := strings.TrimRight(digits, "0")

	if coefficient == "" {
		return "0"
	}

	// Keep the exponent symbolic so even very large JSON exponents need no expanded allocation.
	exponent.Add(exponent, big.NewInt(int64(len(digits)-len(coefficient)-len(fraction))))
	return json.Number(sign + coefficient + "e" + exponent.String())
}

func ValidateOverlayProfile(profile map[string]json.RawMessage) error {
	return validateOverlayProfile(profile)
}

func AdmitCLI(ctx context.Context, cli InstalledCLI) error {
	return admitCLI(ctx, cli)
}
