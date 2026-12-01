package api_client

import (
	"fmt"
)

const BusinessUnitTypeFilterGroup = "filter_group"

// BusinessUnitGroup is a business unit group. The group detail never returns its members; they are
// the units whose parent_group points at the group (see ListBusinessUnitGroupMemberIDs).
type BusinessUnitGroup struct {
	ID                    string   `json:"id,omitempty"`
	Name                  string   `json:"name,omitempty"`
	BUType                string   `json:"bu_type,omitempty"`
	GlobalFilter          *bool    `json:"global_filter,omitempty"`
	ParentGroup           *string  `json:"parent_group,omitempty"`
	AttachedBusinessUnits []string `json:"attached_business_units,omitempty"`
}

type businessUnitGroupMembersRequest struct {
	AttachedBusinessUnits []string `json:"attached_business_units"`
}

// GetBusinessUnitGroup returns nil, nil when the business unit does not exist.
func (client *APIClient) GetBusinessUnitGroup(id string) (*BusinessUnitGroup, error) {
	resp, err := client.Get(businessUnitPath(id))
	if resp != nil && resp.StatusCode() == 404 {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return readData[BusinessUnitGroup](resp)
}

const businessUnitsPath = "/api/business_units"

func businessUnitPath(id string) string {
	return businessUnitsPath + "/" + id
}

func (client *APIClient) listBusinessUnits() ([]BusinessUnitGroup, error) {
	return paginateOffset[BusinessUnitGroup](client, businessUnitsPath, nil, 300, 500)
}

func (client *APIClient) ListBusinessUnitIndex() (map[string]BusinessUnitGroup, error) {
	all, err := client.listBusinessUnits()
	if err != nil {
		return nil, err
	}
	index := make(map[string]BusinessUnitGroup, len(all))
	for _, bu := range all {
		index[bu.ID] = bu
	}
	return index, nil
}

func (client *APIClient) ListBusinessUnitGroupMemberIDs(groupID string) ([]string, error) {
	all, err := client.listBusinessUnits()
	if err != nil {
		return nil, err
	}
	members := []string{}
	for _, bu := range all {
		if bu.ParentGroup != nil && *bu.ParentGroup == groupID {
			members = append(members, bu.ID)
		}
	}
	return members, nil
}

func (client *APIClient) createBusinessUnitGroup(data BusinessUnitGroup) (*BusinessUnitGroup, error) {
	data.BUType = BusinessUnitTypeFilterGroup
	if data.AttachedBusinessUnits == nil {
		data.AttachedBusinessUnits = []string{}
	}
	resp, err := client.PostCreate(businessUnitsPath, struct {
		BusinessUnitGroup
		AttachedBusinessUnits []string `json:"attached_business_units"`
	}{data, data.AttachedBusinessUnits})
	if err != nil {
		return nil, err
	}
	return readData[BusinessUnitGroup](resp)
}

// PATCH, not PUT: a full PUT resets contact_emails and deployment_stages edited outside Terraform.
func (client *APIClient) UpdateBusinessUnitGroup(id string, data BusinessUnitGroup) (*BusinessUnitGroup, error) {
	data.BUType = BusinessUnitTypeFilterGroup
	data.AttachedBusinessUnits = nil
	resp, err := client.Patch(businessUnitPath(id), data)
	if err != nil {
		return nil, err
	}
	return readData[BusinessUnitGroup](resp)
}

// SetBusinessUnitGroupMembers replaces the whole member list.
func (client *APIClient) SetBusinessUnitGroupMembers(id string, members []string) error {
	if members == nil {
		members = []string{}
	}
	_, err := client.Patch(businessUnitPath(id), businessUnitGroupMembersRequest{members})
	return err
}

func (client *APIClient) BusinessUnitGroupCreateOp(data BusinessUnitGroup) CreateOp[BusinessUnitGroup] {
	return CreateOp[BusinessUnitGroup]{
		What:   fmt.Sprintf("business unit group named %q", data.Name),
		ID:     func(o *BusinessUnitGroup) string { return o.ID },
		Create: func() (*BusinessUnitGroup, error) { return client.createBusinessUnitGroup(data) },
		IDs:    func() (map[string]bool, error) { return client.ListBusinessUnitIDsByName(data.Name) },
		Get:    client.GetBusinessUnitGroup,
	}
}
