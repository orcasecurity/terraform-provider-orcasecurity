package api_client

import (
	"encoding/json"
	"fmt"
)

const (
	AzureBlobServiceName          = "azure_blob"
	GoogleCloudStorageServiceName = "google_cloud_storage"
	SnowflakeServiceName          = "snowflake"
)

type scheduledReportDestination struct {
	service    string
	nameField  string
	shareField string
	configID   func(*ScheduledReport) *string
}

var scheduledReportDestinations = []scheduledReportDestination{
	{S3BucketServiceName, "bucket", "share_to_bucket", func(r *ScheduledReport) *string { return &r.BucketConfigID }},
	{AzureBlobServiceName, "azure_blob_container", "share_to_azure_blob", func(r *ScheduledReport) *string { return &r.AzureBlobContainerConfigID }},
	{GoogleCloudStorageServiceName, "google_cloud_storage_template", "share_to_google_cloud_storage", func(r *ScheduledReport) *string { return &r.GoogleCloudStorageConfigID }},
	{SnowflakeServiceName, "snowflake_template", "share_to_snowflake", func(r *ScheduledReport) *string { return &r.SnowflakeConfigID }},
}

func (r ScheduledReport) DestinationConfigIDs() []string {
	ids := []string{}
	for _, d := range scheduledReportDestinations {
		if id := *d.configID(&r); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

func (r ScheduledReport) DestinationConfigID(service string) string {
	for _, d := range scheduledReportDestinations {
		if d.service == service {
			return *d.configID(&r)
		}
	}
	return ""
}

// Configs of other services, or missing from the lookup, are ignored.
func (r *ScheduledReport) AssignDestinationConfigs(serviceByConfigID map[string]string) {
	for _, d := range scheduledReportDestinations {
		*d.configID(r) = ""
	}
	for _, id := range r.ExternalServiceConfigs {
		for _, d := range scheduledReportDestinations {
			if serviceByConfigID[id] == d.service {
				*d.configID(r) = id
			}
		}
	}
}

func MissingConfigIDs(requested, returned []string) []string {
	seen := map[string]bool{}
	for _, id := range returned {
		seen[id] = true
	}
	missing := []string{}
	for _, id := range requested {
		if !seen[id] {
			missing = append(missing, id)
		}
	}
	return missing
}

// A destination managed by id never sends its name: the server fills it from the config, and a
// cleared name would remove the destination.
func applyScheduledReportDestinations(body map[string]json.RawMessage, next ScheduledReport) error {
	delete(body, "external_service_configs")
	for _, d := range scheduledReportDestinations {
		if *d.configID(&next) != "" {
			delete(body, d.nameField)
		}
	}
	ids := next.DestinationConfigIDs()
	if len(ids) == 0 {
		return nil
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	body["external_service_configs"] = raw
	return nil
}

// PATCH with external_service_configs only adds links, so a destination that lost its id is
// unlinked first by switching its share flag off; the main PATCH then restores it.
func scheduledReportUnpinBody(prior, next ScheduledReport) map[string]interface{} {
	var body map[string]interface{}
	for _, d := range scheduledReportDestinations {
		if *d.configID(&prior) != "" && *d.configID(&next) == "" {
			if body == nil {
				body = map[string]interface{}{}
			}
			body[d.shareField] = false
		}
	}
	return body
}

func (client *APIClient) ListExternalServiceConfigServices() (map[string]string, error) {
	resp, err := client.Get(externalServiceConfigPath)
	if err != nil {
		return nil, fmt.Errorf("could not list integrations: %w", err)
	}
	rows := struct {
		Data []struct {
			ID          string `json:"id"`
			ServiceName string `json:"service_name"`
		} `json:"data"`
	}{}
	if err := resp.ReadJSON(&rows); err != nil {
		return nil, fmt.Errorf("failed to decode integrations list: %w", err)
	}
	services := make(map[string]string, len(rows.Data))
	for _, row := range rows.Data {
		services[row.ID] = row.ServiceName
	}
	return services, nil
}
