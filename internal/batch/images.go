package batch

import (
	"context"
	"fmt"

	"monitor/internal/model"
)

// ImageChecker resolves project images against the registry.
type ImageChecker interface {
	ManifestURL(namespace, imageID string) string
	Lookup(ctx context.Context, urls []string) map[string]model.ImageResult
}

// ResolveImages fills the registry status of every project image in place and
// returns the registry's health as seen by this lookup. The manifest URL uses
// the CronWorkflow's namespace and the image ID.
//
// The image ids that a project's values.yaml declares on the own environment
// (BatchDeploy.ImageID) are checked as well and kept with their entry. They
// do not count towards the registry's health: the file is the project team's,
// and what it declares is not what runs.
func ResolveImages(ctx context.Context, views []model.CronWorkflow, projects []model.Project, checker ImageChecker) model.SourceHealth {
	var urls []string
	for i := range views {
		for j := range views[i].Images {
			image := &views[i].Images[j]
			if image.ImageID != "" {
				image.URL = checker.ManifestURL(views[i].Namespace, image.ImageID)
				urls = append(urls, image.URL)
			}
		}
	}
	var declared []*model.ImageResult
	for _, project := range projects {
		for _, environment := range project.Environments {
			if !environment.Own {
				continue
			}
			for j := range environment.Deploys {
				if deploy := &environment.Deploys[j]; imageID.MatchString(deploy.ImageID) {
					deploy.Image = &model.ImageResult{Reference: deploy.ImageID, ImageID: deploy.ImageID, URL: checker.ManifestURL(project.Namespace, deploy.ImageID), Status: model.ImageUnknown}
					declared = append(declared, deploy.Image)
					urls = append(urls, deploy.Image.URL)
				}
			}
		}
	}
	// one lookup for both: the checker forgets an expired image that a lookup does not name
	results := checker.Lookup(ctx, urls)

	for _, image := range declared {
		if result, found := results[image.URL]; found {
			image.Status, image.Error, image.CheckedAt = result.Status, result.Error, result.CheckedAt
		}
	}
	health := model.SourceHealth{State: model.StateReady}
	failed := make(map[string]struct{})
	for i := range views {
		for j := range views[i].Images {
			image := &views[i].Images[j]
			result, found := results[image.URL]
			if image.URL == "" || !found {
				continue
			}
			image.Status, image.Error, image.CheckedAt = result.Status, result.Error, result.CheckedAt
			switch {
			case result.Status == model.ImageError || result.Status == model.ImageUnknown:
				failed[image.URL] = struct{}{}
			case result.CheckedAt != nil && (health.LastSuccess == nil || result.CheckedAt.After(*health.LastSuccess)):
				checkedAt := *result.CheckedAt
				health.LastSuccess = &checkedAt
			}
		}
	}
	if len(failed) > 0 {
		health.State = model.StateDegraded
		health.Error = fmt.Sprintf("%d image checks failed", len(failed))
	}
	return health
}
