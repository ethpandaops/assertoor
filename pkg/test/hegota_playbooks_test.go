package test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ethpandaops/assertoor/pkg/helper"
	"github.com/ethpandaops/assertoor/pkg/scheduler"
	"github.com/ethpandaops/assertoor/pkg/tasks"
	"github.com/ethpandaops/assertoor/pkg/types"
	"github.com/ethpandaops/assertoor/pkg/vars"
	"github.com/ethpandaops/spamoor/scenarios"
	"github.com/itchyny/gojq"
	"github.com/sirupsen/logrus"
	"gopkg.in/yaml.v3"
)

func TestHegotaPlaybooksValid(t *testing.T) {
	playbooksDir := filepath.Join("..", "..", "playbooks", "hegota-dev")

	entries, err := os.ReadDir(playbooksDir)
	if err != nil {
		t.Fatalf("read hegota-dev playbooks dir: %v", err)
	}

	descriptorsByName := make(map[string]*types.TaskDescriptor, len(tasks.AvailableTaskDescriptors))
	for _, desc := range tasks.AvailableTaskDescriptors {
		descriptorsByName[desc.Name] = desc
	}

	logger := logrus.New()
	logger.SetLevel(logrus.ErrorLevel)

	validated := 0

	for _, entry := range entries {
		if entry.IsDir() || entry.Name() == "_header.yaml" || !strings.HasSuffix(entry.Name(), ".yaml") {
			continue
		}

		playbookPath := filepath.Join(playbooksDir, entry.Name())
		validated++

		t.Run(entry.Name(), func(t *testing.T) {
			globalVars := vars.NewVariables(nil)
			extCfg := &types.ExternalTestConfig{File: playbookPath}

			testCfg, testVars, _, _, loadErr := LoadExternalTestConfig(t.Context(), globalVars, extCfg)
			if loadErr != nil {
				t.Fatalf("LoadExternalTestConfig failed: %v", loadErr)
			}

			if testCfg.ID == "" {
				t.Fatal("playbook id is empty")
			}

			if testCfg.Name == "" {
				t.Fatal("playbook name is empty")
			}

			if len(testCfg.Tasks) == 0 {
				t.Fatal("playbook has no tasks")
			}

			sched := scheduler.NewTaskScheduler(logger, nil, testVars, 1)

			for i := range testCfg.Tasks {
				validateRawTask(t, sched, descriptorsByName, &testCfg.Tasks[i])
			}

			for i := range testCfg.CleanupTasks {
				validateRawTask(t, sched, descriptorsByName, &testCfg.CleanupTasks[i])
			}
		})
	}

	if validated < 5 {
		t.Fatalf("expected at least 5 hegota-dev playbooks, validated %d", validated)
	}

	// Verify playbooks/_index.yaml registers hegota-dev and all validated playbooks.
	indexBytes, err := os.ReadFile(filepath.Join("..", "..", "playbooks", "_index.yaml"))
	if err != nil {
		t.Fatalf("read playbooks/_index.yaml: %v", err)
	}

	var index struct {
		Folders []struct {
			Path string `yaml:"path"`
		} `yaml:"folders"`
		Playbooks []struct {
			File string `yaml:"file"`
		} `yaml:"playbooks"`
	}

	if err := yaml.Unmarshal(indexBytes, &index); err != nil {
		t.Fatalf("unmarshal playbooks/_index.yaml: %v", err)
	}

	foundFolder := false

	for _, f := range index.Folders {
		if f.Path == "hegota-dev" {
			foundFolder = true
			break
		}
	}

	if !foundFolder {
		t.Fatal("playbooks/_index.yaml missing hegota-dev folder entry")
	}

	indexedHegota := 0

	for _, p := range index.Playbooks {
		if strings.HasPrefix(p.File, "hegota-dev/") {
			indexedHegota++
		}
	}

	if indexedHegota != validated {
		t.Fatalf("playbooks/_index.yaml lists %d hegota-dev playbooks, disk has %d", indexedHegota, validated)
	}
}

func validateRawTask(
	t *testing.T,
	sched *scheduler.TaskScheduler,
	descriptorsByName map[string]*types.TaskDescriptor,
	rawTask helper.IRawMessage,
) {
	t.Helper()

	taskOpts, err := sched.ParseTaskOptions(rawTask)
	if err != nil {
		t.Fatalf("ParseTaskOptions failed: %v", err)
	}

	desc, ok := descriptorsByName[taskOpts.Name]
	if !ok {
		t.Fatalf("unknown task type %q (title: %q)", taskOpts.Name, taskOpts.Title)
	}

	if taskOpts.If != "" {
		validateJQQuery(t, taskOpts.Name+" if", taskOpts.If)
	}

	cfgType := reflect.TypeOf(desc.Config)
	validYAMLFields := yamlFieldNames(cfgType)

	// Strictly decode static config into a fresh copy of the task's Config struct,
	// rejecting any unknown or misspelled field names.
	cfgPtr := reflect.New(cfgType)
	cfgPtr.Elem().Set(reflect.ValueOf(desc.Config))

	if taskOpts.Config != nil {
		// Reject any unknown or misspelled config keys.
		var rawMap map[string]any
		if err := taskOpts.Config.Unmarshal(&rawMap); err != nil {
			t.Fatalf("task %q (%q) config unmarshal to map failed: %v", taskOpts.Name, taskOpts.Title, err)
		}

		for cfgKey := range rawMap {
			if !validYAMLFields[cfgKey] {
				t.Fatalf("task %q (%q) config key %q is not a valid config field", taskOpts.Name, taskOpts.Title, cfgKey)
			}
		}

		// Decode through the same RawMessage.Unmarshal path used by Task.LoadConfig.
		if err := taskOpts.Config.Unmarshal(cfgPtr.Interface()); err != nil {
			t.Fatalf("task %q (%q) config decode failed: %v", taskOpts.Name, taskOpts.Title, err)
		}
	}

	// Verify every configVars key maps to a real field on the task's Config struct
	// and every jq query parses cleanly.
	for cfgKey, query := range taskOpts.ConfigVars {
		if !validYAMLFields[cfgKey] {
			t.Fatalf("task %q (%q) configVars key %q is not a valid config field", taskOpts.Name, taskOpts.Title, cfgKey)
		}

		validateJQQuery(t, taskOpts.Name+" configVars."+cfgKey, query)
	}

	// Verify spamoor scenario names exist when run_spamoor_scenario is used.
	if taskOpts.Name == "run_spamoor_scenario" {
		scenarioName := cfgPtr.Elem().FieldByName("ScenarioName").String()
		if scenarioName == "" || scenarios.GetScenario(scenarioName) == nil {
			t.Fatalf("task %q (%q) references unknown spamoor scenario %q", taskOpts.Name, taskOpts.Title, scenarioName)
		}
	}

	// Recursively validate nested child tasks.
	elem := cfgPtr.Elem()
	for _, fieldName := range []string{"Tasks"} {
		f := elem.FieldByName(fieldName)
		if f.IsValid() && f.Kind() == reflect.Slice {
			for i := 0; i < f.Len(); i++ {
				item := f.Index(i).Addr().Interface()
				if raw, ok := item.(helper.IRawMessage); ok {
					validateRawTask(t, sched, descriptorsByName, raw)
				}
			}
		}
	}

	for _, fieldName := range []string{"Task", "BackgroundTask", "ForegroundTask"} {
		f := elem.FieldByName(fieldName)
		if f.IsValid() && f.Kind() == reflect.Pointer && !f.IsNil() {
			if raw, ok := f.Interface().(helper.IRawMessage); ok {
				validateRawTask(t, sched, descriptorsByName, raw)
			}
		}
	}
}

func validateJQQuery(t *testing.T, label, queryStr string) {
	t.Helper()

	q := queryStr
	if !strings.HasPrefix(q, ".") {
		q = "." + q
	}

	if _, err := gojq.Parse(q); err != nil {
		t.Fatalf("invalid jq expression for %s (%q): %v", label, queryStr, err)
	}
}

func yamlFieldNames(t reflect.Type) map[string]bool {
	fields := make(map[string]bool)

	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}

		tag := f.Tag.Get("yaml")
		if tag == "-" {
			continue
		}

		name := strings.Split(tag, ",")[0]
		if name == "" {
			name = strings.ToLower(f.Name)
		}

		fields[name] = true
	}

	return fields
}
