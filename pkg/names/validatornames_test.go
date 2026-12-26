package names

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/sirupsen/logrus"
)

// a key without a range names exactly one validator, ranges include both ends
func TestLoadValidatorNames(t *testing.T) {
	const singleName, rangeName = "single", "range"

	yamlPath := filepath.Join(t.TempDir(), "names.yaml")
	if err := os.WriteFile(yamlPath, []byte("\"5\": single\n\"10-12\": range\n"), 0o600); err != nil {
		t.Fatalf("error writing names file: %v", err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"ranges":{"5":"single","10-12":"range"}}`))
	}))
	defer server.Close()

	configs := map[string]*Config{
		"inventory":     {Inventory: map[string]string{"5": singleName, "10-12": rangeName}},
		"inventoryYaml": {InventoryYaml: yamlPath},
		"inventoryUrl":  {InventoryURL: server.URL},
	}

	expected := map[uint64]string{
		4: "", 5: singleName, 6: "",
		9: "", 10: rangeName, 11: rangeName, 12: rangeName, 13: "",
	}

	for source, config := range configs {
		t.Run(source, func(t *testing.T) {
			vn := NewValidatorNames(config, logrus.New())
			vn.LoadValidatorNames()

			for index, name := range expected {
				if got := vn.GetValidatorName(index); got != name {
					t.Errorf("validator %v: expected name %q, got %q", index, name, got)
				}
			}
		})
	}
}
