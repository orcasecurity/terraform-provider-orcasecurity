resource "orcasecurity_business_unit" "aws" {
  name = "AWS"

  filter_data = {
    cloud_providers = ["aws"]
  }
}

resource "orcasecurity_business_unit" "azure" {
  name = "Azure"

  filter_data = {
    cloud_providers = ["azure"]
  }
}

// Members must have the same global_filter value as the group.
resource "orcasecurity_business_unit_group" "cloud" {
  name          = "Cloud"
  global_filter = true

  attached_business_units = [
    orcasecurity_business_unit.aws.id,
    orcasecurity_business_unit.azure.id,
  ]
}
