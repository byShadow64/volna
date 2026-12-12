package panel

import (
	"slices"

	"github.com/byShadow64/volna/internal/probe"
	"github.com/byShadow64/volna/internal/profiles"
)

// Localization belongs to one desktop connection. Keep the controller's
// shared reports and all IDs immutable, including on a live language switch.
func localizedReport(report probe.Report) probe.Report {
	report.Results = slices.Clone(report.Results)
	for i, r := range report.Results {
		report.Results[i].Detail = English(r.Detail)
	}
	return report
}

func localizedOptions(options []profiles.Option) []profiles.Option {
	copy := slices.Clone(options)
	for i, option := range copy {
		copy[i].Name = English(option.Name)
		copy[i].Description = English(option.Description)
	}
	return copy
}

func (r *response) localize() {
	r.Error = English(r.Error)
	v := &r.State
	v.Error, v.Progress, v.Message = English(v.Error), English(v.Progress), English(v.Message)
	v.Native, v.System = localizedOptions(v.Native), localizedOptions(v.System)
	v.Categories = slices.Clone(v.Categories)
	for i, category := range v.Categories {
		v.Categories[i].Name = English(category.Name)
		v.Categories[i].Examples = English(category.Examples)
	}
	if v.Reference != nil {
		report := localizedReport(*v.Reference)
		v.Reference = &report
	}
	v.Measurements = slices.Clone(v.Measurements)
	for i, m := range v.Measurements {
		v.Measurements[i].Report = localizedReport(m.Report)
	}
}
