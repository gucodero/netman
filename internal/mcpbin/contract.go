package mcpbin

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

const (
	maxContractBytes = 1 << 20
	maxContractWork  = 10000
)

func readContract(root *os.Root, name string) ([]byte, error) {
	info, err := root.Stat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("contract must be a regular file")
	}
	f, err := root.OpenFile(name, os.O_RDONLY|contractNonblock, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err = f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("contract must be a regular file")
	}
	if info.Size() > maxContractBytes {
		return nil, fmt.Errorf("contract exceeds %d bytes", maxContractBytes)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxContractBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxContractBytes {
		return nil, fmt.Errorf("contract exceeds %d bytes", maxContractBytes)
	}
	return data, nil
}

// The input and all expansions draw from one budget. Charge large scalar
// values too, since references can repeat them in many generated schemas.
type contractBudget struct{ remaining int }

func (b *contractBudget) spend(work int) error {
	b.remaining -= work
	if b.remaining < 0 {
		return errors.New("OpenAPI contract exceeds the work limit")
	}
	return nil
}

func (b *contractBudget) checkYAML(node *yaml.Node, depth int) error {
	if node.Kind == yaml.AliasNode || node.Anchor != "" || node.ShortTag() == "!!merge" {
		return errors.New("YAML aliases, anchors, and merges are unsupported")
	}
	if depth > 128 {
		return errors.New("OpenAPI document exceeds the nesting limit")
	}
	if err := b.spend(1 + len(node.Value)/64); err != nil {
		return err
	}
	for _, child := range node.Content {
		if err := b.checkYAML(child, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func (b *contractBudget) chargeValue(value any) error {
	if err := b.spend(1); err != nil {
		return err
	}
	switch value := value.(type) {
	case apiObject:
		for key, child := range value {
			if err := b.spend(len(key) / 64); err != nil {
				return err
			}
			if err := b.chargeValue(child); err != nil {
				return err
			}
		}
	case []any:
		for _, child := range value {
			if err := b.chargeValue(child); err != nil {
				return err
			}
		}
	case string:
		return b.spend(len(value) / 64)
	case json.Number:
		// Exact schema arithmetic allocates according to the exponent,
		// which can be much larger than the JSON token itself.
		number := value.String()
		if i := strings.IndexAny(number, "eE"); i >= 0 {
			exponent, err := strconv.Atoi(number[i+1:])
			if err != nil || exponent < -len(number)-324 || exponent > len(number)+324 {
				return errors.New("schema number exponent out of range")
			}
		}
		return b.spend(len(number) / 64)
	}
	return nil
}
