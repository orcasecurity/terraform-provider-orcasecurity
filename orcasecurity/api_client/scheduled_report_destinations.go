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

func applyScheduledReportDestinations(body map[string]json.RawMessage, prior *ScheduledReport, next ScheduledReport) error {
	delete(body, "external_service_configs")
	var held map[string]json.RawMessage
	if prior != nil {
		var err error
		if held, err = scheduledReportFields(*prior); err != nil {
			return err
		}
	}
	for _, d := range scheduledReportDestinations {
		linked := *d.configID(&next) != ""
		if prior != nil && *d.configID(prior) != "" && (isScheduledReportZero(body[d.nameField]) || string(body[d.nameField]) == string(held[d.nameField])) {
			linked = true
		}
		if linked {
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
