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
	resp, err := client.Get(fmt.Sprintf("/api/business_units/%s", id))
	if resp != nil && resp.StatusCode() == 404 {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return readData[BusinessUnitGroup](resp)
}

// ListBusinessUnitGroupMemberIDs filters locally on parent_group; the list endpoint has no such filter.
func (client *APIClient) ListBusinessUnitGroupMemberIDs(groupID string) ([]string, error) {
	all, err := paginateOffset[BusinessUnitGroup](client, "/api/business_units", nil, 300, 500)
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
	resp, err := client.PostCreate("/api/business_units", struct {
		BusinessUnitGroup
		AttachedBusinessUnits []string `json:"attached_business_units"`
	}{data, data.AttachedBusinessUnits})
	if err != nil {
		return nil, err
	}
	return readData[BusinessUnitGroup](resp)
}

// UpdateBusinessUnitGroup updates name and global_filter only; members go through SetBusinessUnitGroupMembers.
func (client *APIClient) UpdateBusinessUnitGroup(id string, data BusinessUnitGroup) (*BusinessUnitGroup, error) {
	data.BUType = BusinessUnitTypeFilterGroup
	data.AttachedBusinessUnits = nil
	resp, err := client.Put(fmt.Sprintf("/api/business_units/%s", id), data)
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
	_, err := client.Patch(fmt.Sprintf("/api/business_units/%s", id), businessUnitGroupMembersRequest{members})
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
