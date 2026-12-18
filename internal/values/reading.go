package values

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"monitor/internal/model"
	"monitor/internal/yamlsafe"

	"sigs.k8s.io/yaml"
)

// The values of one batchDeploys entry that are read, in a fixed order.
const (
	fImageID = iota
	fExperimentID
	fRunID
	fLimit
	fEnabled
	fEnabledIsBool // "bool" when enabled is a YAML boolean, not text that reads like one
	fCron
	fInput               // server, database, schema, table
	fOutput = fInput + 4 // the same four
	fields  = fOutput + 4
)

var (
	entryKeys   = map[int]string{fImageID: "imageId", fExperimentID: "experimentId", fRunID: "runId", fLimit: "limit", fEnabled: "enabled", fCron: "cronExpression"}
	tableKeys   = map[int]string{fInput: "inputDB", fOutput: "outputDB"}
	tableFields = [4]string{"server", "database", "schema", "table"}
	projectKeys = [3]string{"team", "name", "description"}
)

// notShown never equals a value of the file: it stands for something the
// chart may print in more than one way.
const notShown = "\x00"

// shown is a value as a chart template prints it. A number that is not whole
// prints one way in a template and another through toJson (1e-05, 0.00001),
// so it is no name until it is written in quotes. A large whole number prints
// as Helm prints it (1.2345678e+07), which is not how it is written: such a
// file is refused until the number is written in quotes, as it should be.
func shown(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case bool:
		return fmt.Sprint(v)
	case float64:
		if v != math.Trunc(v) {
			return notShown
		}
		return fmt.Sprint(v)
	}
	return ""
}

// reading is a file's values in a fixed order: the project's own, then those
// of every batchDeploys entry.
type reading struct {
	project [3]string
	entries [][fields]string
}

// The shapes the chart expects. Something of another shape is not skipped:
// a template walks a mapping the way it walks a list, so batchDeploys written
// as a mapping still gives jobs, and would show as "no tables" here.
func mapping(n *yamlsafe.Node, what string) (map[string]*yamlsafe.Node, error) {
	entries, err := yamlsafe.Map(n)
	if err == nil && entries == nil && n != nil && n.Tag != "!!null" {
		err = fmt.Errorf("%s is not a mapping", what)
	}
	return entries, err
}

// written returns the values as they stand in the file.
func written(data []byte) (reading, error) {
	var out reading
	root, err := yamlsafe.Parse(data, maxFile, maxNodes)
	if err != nil {
		return out, err
	}
	top, err := mapping(root, "the file")
	if err != nil {
		return out, err
	}
	project, err := mapping(top["project"], "project")
	if err != nil {
		return out, err
	}
	for i, key := range projectKeys {
		// a list or a mapping here is left out, not refused: these are not table names
		out.project[i], _ = yamlsafe.Text(project[key])
	}
	entries, isList := yamlsafe.List(project["batchDeploys"])
	if list := project["batchDeploys"]; !isList && list != nil && list.Tag != "!!null" {
		return out, errors.New("batchDeploys is not a list")
	}
	out.entries = make([][fields]string, len(entries))
	for i, entry := range entries {
		deploy, err := mapping(entry, "a batchDeploys entry")
		if err != nil {
			return out, err
		}
		if deploy == nil {
			return out, errors.New("a batchDeploys entry is empty")
		}
		// a list or a mapping where a value belongs prints as something in a template, and would show as nothing here
		text := func(n *yamlsafe.Node) (string, error) {
			value, ok := yamlsafe.Text(n)
			if !ok && n != nil && n.Tag != "!!null" {
				return "", errors.New("a value in batchDeploys is a list or a mapping")
			}
			return value, nil
		}
		for at, key := range entryKeys {
			if out.entries[i][at], err = text(deploy[key]); err != nil {
				return out, err
			}
		}
		if enabled := deploy["enabled"]; enabled != nil && enabled.Tag == "!!bool" {
			// True and TRUE are booleans too, and the chart prints them as true
			out.entries[i][fEnabled], out.entries[i][fEnabledIsBool] = strings.ToLower(enabled.Value), "bool"
		}
		for at, key := range tableKeys {
			table, err := mapping(deploy[key], key)
			if err != nil {
				return out, err
			}
			for j, field := range tableFields {
				if out.entries[i][at+j], err = text(table[field]); err != nil {
					return out, err
				}
			}
		}
	}
	return out, nil
}

// chartReading returns the same values as the chart gets them. Helm reads a
// values file with sigs.k8s.io/yaml, a YAML 1.1 reader: to it an unquoted
// 017 is 15, on is true, and a key may be given by a tag or a merge. It
// expands aliases while reading, so it is used only on a file that yamlsafe
// has already accepted.
func chartReading(data []byte) (reading, error) {
	var out reading
	var file any
	if err := yaml.Unmarshal(data, &file); err != nil {
		return out, errors.New("not valid YAML")
	}
	top, _ := file.(map[string]any)
	project, _ := top["project"].(map[string]any)
	for i, key := range projectKeys {
		out.project[i] = shown(project[key])
	}
	entries, _ := project["batchDeploys"].([]any)
	out.entries = make([][fields]string, len(entries))
	for i, entry := range entries {
		deploy, _ := entry.(map[string]any)
		for at, key := range entryKeys {
			out.entries[i][at] = shown(deploy[key])
		}
		if _, isBool := deploy["enabled"].(bool); isBool {
			out.entries[i][fEnabledIsBool] = "bool"
		}
		for at, key := range tableKeys {
			table, _ := deploy[key].(map[string]any)
			for j, field := range tableFields {
				out.entries[i][at+j] = shown(table[field])
			}
		}
	}
	return out, nil
}

func table(values []string) *model.TableRef {
	ref := model.TableRef{Server: values[0], Database: values[1], Schema: values[2], Table: values[3]}
	if ref == (model.TableRef{}) {
		return nil
	}
	return &ref
}
