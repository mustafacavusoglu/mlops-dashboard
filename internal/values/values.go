// Package values reads, from each project's own repository, the values.yaml
// its chart is deployed with: the project's team, name and description, and
// its batchDeploys entries (image, experiment, schedule, tables). It reads
// the file on the branch of this cluster's environment and on the branches
// of the other environments, so the dashboard shows where each project is
// deployed and with what.
//
// The file is written by the project's team, so it is read as something a
// stranger wrote: never expanded (see yamlsafe), and shown only where what is
// written and what the chart reads are the same. Only the fields named here
// are kept; everything else in it (users, e-mail addresses) is dropped while
// parsing.
package values

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"monitor/internal/display"
	"monitor/internal/model"
)

const (
	maxFile        = 256 << 10      // bytes of a values.yaml that is read
	maxNodes       = 20000          // YAML values in it
	maxDeploys     = 200            // batchDeploys of one file; a file with more is refused
	maxDescription = 500            // bytes of project.description that are shown
	maxErrors      = 5              // readings named in the health message
	maxStale       = 24 * time.Hour // a file that cannot be read keeps what was read last for this long
)

// File is what one values.yaml says.
type File struct {
	Team, Name, Description string
	Deploys                 []model.BatchDeploy
}

// Parse reads a values.yaml: project.team, name and description, and every
// project.batchDeploys entry.
//
// What is shown must be what the job gets, no more and no less. The file is
// therefore read twice, as it is written and as the chart reads it, and is
// refused when the two differ in any value of batchDeploys: a name that YAML
// takes for a number or for yes/no (the fix is to write it in quotes), or a
// file made to show one table here and give the job another. It is refused
// as well when such a value cannot be shown as it is (see display.Showable),
// or when there are more entries than are kept: nothing is left out
// silently. The project's team, name and description are not table names: one
// that cannot be shown as it is, is left empty and the file is still read.
func Parse(data []byte) (File, error) {
	file, chart := File{Deploys: []model.BatchDeploy{}}, reading{}
	asWritten, err := written(data)
	if err == nil {
		chart, err = chartReading(data)
	}
	if err != nil {
		return file, err
	}
	if len(chart.entries) != len(asWritten.entries) {
		return file, errors.New("batchDeploys is not read the same way by the chart")
	}
	if len(asWritten.entries) > maxDeploys {
		return file, fmt.Errorf("more than %d batchDeploys", maxDeploys)
	}
	project, limits := [3]string{}, [3]int{display.MaxName, display.MaxName, maxDescription}
	for i, value := range asWritten.project {
		if value == chart.project[i] && display.Showable(value, limits[i]) {
			project[i] = value
		}
	}
	file.Team, file.Name, file.Description = project[0], project[1], project[2]
	for i, values := range asWritten.entries {
		if values != chart.entries[i] {
			return file, errors.New("a value of batchDeploys is read differently by the chart than it is written: write names in quotes")
		}
		// the schedule is shown as cron reads it: any white space parts two fields
		values[fCron] = strings.Join(strings.Fields(values[fCron]), " ")
		for _, value := range values {
			if !display.Showable(value, display.MaxName) {
				return file, fmt.Errorf("a value of batchDeploys cannot be shown as it is: a space at an end, a line break, more than %d bytes, or a character that is not ASCII or a Latin letter", display.MaxName)
			}
		}
		deploy := model.BatchDeploy{
			ImageID: values[fImageID], ExperimentID: values[fExperimentID], RunID: values[fRunID], Limit: values[fLimit], Cron: values[fCron],
			Input: table(values[fInput:fOutput]), Output: table(values[fOutput:]),
		}
		// only a YAML boolean is one: "false" in quotes is text, which a template takes for true
		if values[fEnabledIsBool] == "bool" {
			enabled := values[fEnabled] == "true"
			deploy.Enabled = &enabled
		}
		file.Deploys = append(file.Deploys, deploy)
	}
	return file, nil
}
