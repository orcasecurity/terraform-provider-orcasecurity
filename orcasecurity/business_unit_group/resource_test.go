package business_unit_group_test

import (
	"fmt"
	"reflect"
	"regexp"
	"terraform-provider-orcasecurity/orcasecurity"
	"terraform-provider-orcasecurity/orcasecurity/internal/acctest"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const (
	group  = "orcasecurity_business_unit_group.test"
	prefix = "tf-acc-bug-"

	membersCountAttr = "attached_business_units.#"
	globalFilterAttr = "global_filter"
	memberAName      = "member-a"
	mismatchName     = "mismatch"
)

func memberUnit(key, name string, global bool) string {
	return fmt.Sprintf(`
resource "orcasecurity_business_unit" %q {
  name          = %q
  global_filter = %t
  filter_data   = { cloud_providers = ["aws"] }
}
`, key, prefix+name, global)
}

func groupConfig(name string, global bool, members, extra string) string {
	attached := fmt.Sprintf("attached_business_units = [%s]", members)
	return orcasecurity.TestProviderConfig + extra + fmt.Sprintf(`
resource "orcasecurity_business_unit_group" "test" {
  name          = %q
  global_filter = %t
  %s
}
`, prefix+name, global, attached)
}

func twoUnits() string {
	return memberUnit("a", memberAName, true) + memberUnit("b", "member-b", true)
}

func ids(keys ...string) string {
	out := ""
	for i, k := range keys {
		if i > 0 {
			out += ", "
		}
		out += fmt.Sprintf("orcasecurity_business_unit.%s.id", k)
	}
	return out
}

func emptyPlan() resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}
}

func TestAccBusinessUnitGroup_Lifecycle(t *testing.T) {
	units := twoUnits()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { orcasecurity.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: groupConfig("grp", true, ids("a"), units),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(group, "name", prefix+"grp"),
					resource.TestCheckResourceAttr(group, globalFilterAttr, "true"),
					resource.TestCheckResourceAttr(group, membersCountAttr, "1"),
				),
				ConfigPlanChecks: emptyPlan(),
			},
			{ResourceName: group, ImportState: true, ImportStateVerify: true},
			{
				Config: groupConfig("grp", true, ids("a", "b"), units),
				Check:  resource.TestCheckResourceAttr(group, membersCountAttr, "2"),
			},
			{Config: groupConfig("grp", true, ids("a", "b"), units), PlanOnly: true},
			{
				Config: groupConfig("grp", true, ids("b"), units),
				Check:  resource.TestCheckResourceAttr(group, membersCountAttr, "1"),
			},
			{
				Config: groupConfig("grp", true, ids("a"), units),
				Check:  resource.TestCheckResourceAttrPair(group, "attached_business_units.0", "orcasecurity_business_unit.a", "id"),
			},
			{Config: groupConfig("grp", true, ids("a"), units), PlanOnly: true},
			{
				Config: groupConfig("grp-renamed", true, "", units),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(group, "name", prefix+"grp-renamed"),
					resource.TestCheckResourceAttr(group, membersCountAttr, "0"),
				),
			},
			{
				Config: groupConfig("grp-renamed", false, "", units),
				Check:  resource.TestCheckResourceAttr(group, globalFilterAttr, "false"),
			},
		},
	})
}

func TestAccBusinessUnitGroup_GlobalFilterMismatch(t *testing.T) {
	units := memberUnit("a", memberAName, true)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { orcasecurity.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      groupConfig(mismatchName, false, ids("a"), units),
				ExpectError: regexp.MustCompile(`(?is)Incompatible business unit group.*same\s+global_filter\s+as\s+the\s+group`),
			},
			{Config: groupConfig(mismatchName, false, "", units)},
			{
				Config:      groupConfig(mismatchName, false, ids("a"), units),
				ExpectError: regexp.MustCompile(`(?is)Incompatible business unit group.*same\s+global_filter`),
			},
		},
	})
}

func TestAccBusinessUnitGroup_MemberEditKeepsMembership(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { orcasecurity.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: groupConfig("keep", true, ids("a"), memberUnit("a", memberAName, true))},
			{
				Config: groupConfig("keep", true, ids("a"), memberUnit("a", "member-a-renamed", true)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("orcasecurity_business_unit.a", "name", prefix+"member-a-renamed"),
					resource.TestCheckResourceAttr(group, membersCountAttr, "1"),
				),
				ConfigPlanChecks: emptyPlan(),
			},
			{Config: groupConfig("keep", true, ids("a"), memberUnit("a", "member-a-renamed", true)), PlanOnly: true},
		},
	})
}

func TestAccBusinessUnitGroup_ImportIntoBusinessUnitFails(t *testing.T) {
	units := memberUnit("imp", "import-target", true)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { orcasecurity.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: groupConfig("imp", true, "", units)},
			{
				Config:       groupConfig("imp", true, "", units),
				ResourceName: "orcasecurity_business_unit.imp",
				ImportState:  true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					return s.RootModule().Resources[group].Primary.ID, nil
				},
				ExpectError: regexp.MustCompile(`orcasecurity_business_unit_group`),
			},
		},
	})
}

func TestAccBusinessUnitGroup_DeleteDetachesMembers(t *testing.T) {
	unit := memberUnit("a", memberAName, true)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { orcasecurity.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: groupConfig("del", true, ids("a"), unit)},
			{
				Config: orcasecurity.TestProviderConfig + unit,
				Check: func(s *terraform.State) error {
					member, err := acctest.APIClient(t).GetBusinessUnitGroup(s.RootModule().Resources["orcasecurity_business_unit.a"].Primary.ID)
					if err != nil || member == nil {
						return fmt.Errorf("member must still exist after the group is destroyed: %v", err)
					}
					if member.ParentGroup != nil {
						return fmt.Errorf("member is still attached to group %s", *member.ParentGroup)
					}
					return nil
				},
			},
			{Config: orcasecurity.TestProviderConfig + unit, PlanOnly: true},
		},
	})
}

func TestAccBusinessUnitGroup_DriftWhenMemberRemovedOutOfBand(t *testing.T) {
	units := memberUnit("a", memberAName, true)
	cfg := groupConfig("drift", true, ids("a"), units)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { orcasecurity.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: func(s *terraform.State) error {
					return acctest.APIClient(t).SetBusinessUnitGroupMembers(s.RootModule().Resources[group].Primary.ID, nil)
				},
				ExpectNonEmptyPlan: true,
			},
			{Config: cfg, PlanOnly: true, ExpectNonEmptyPlan: true},
			{Config: cfg, Check: resource.TestCheckResourceAttr(group, membersCountAttr, "1")},
		},
	})
}

func TestAccBusinessUnitGroup_GlobalFilterFlipWithMemberSwap(t *testing.T) {
	units := memberUnit("g", "global-member", true) + memberUnit("p", "private-member", false)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { orcasecurity.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: groupConfig("flip", true, ids("g"), units)},
			{
				Config: groupConfig("flip", false, ids("p"), units),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(group, globalFilterAttr, "false"),
					resource.TestCheckResourceAttrPair(group, "attached_business_units.0", "orcasecurity_business_unit.p", "id"),
				),
				ConfigPlanChecks: emptyPlan(),
			},
			{
				Config: groupConfig("flip", true, "", units),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(group, globalFilterAttr, "true"),
					resource.TestCheckResourceAttr(group, membersCountAttr, "0"),
				),
			},
			{
				Config:      groupConfig("flip", false, ids("g"), units),
				ExpectError: regexp.MustCompile(`(?is)same\s+global_filter\s+as\s+the\s+group`),
			},
			{
				Config: groupConfig("flip", true, "", units),
				Check: func(s *terraform.State) error {
					id := s.RootModule().Resources[group].Primary.ID
					client := acctest.APIClient(t)
					got, err := client.GetBusinessUnitGroup(id)
					if err != nil || got == nil || got.GlobalFilter == nil || !*got.GlobalFilter {
						return fmt.Errorf("a rejected flip must leave global_filter true: %+v, %v", got, err)
					}
					members, err := client.ListBusinessUnitGroupMemberIDs(id)
					if err != nil || len(members) != 0 {
						return fmt.Errorf("a rejected flip must leave the members unchanged: %v, %v", members, err)
					}
					return nil
				},
			},
		},
	})
}

func orgMemberEmail(t *testing.T) string {
	t.Helper()
	users, err := acctest.APIClient(t).ListUsers()
	if err != nil {
		t.Fatalf("listing org users: %v", err)
	}
	for _, user := range users {
		if user.Email != "" {
			return user.Email
		}
	}
	t.Fatal("the test organization has no member with an email to use as a contact")
	return ""
}

func TestAccBusinessUnitGroup_RenameKeepsContactDetails(t *testing.T) {
	cfg := func(name string) string { return groupConfig(name, true, "", "") }
	var email string
	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			orcasecurity.TestAccPreCheck(t)
			email = orgMemberEmail(t)
		},
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg("details"),
				Check: func(s *terraform.State) error {
					_, err := acctest.APIClient(t).Patch("/api/business_units/"+s.RootModule().Resources[group].Primary.ID,
						map[string]any{"contact_emails": []string{email}, "deployment_stages": []string{"prod"}})
					return err
				},
			},
			{
				Config: cfg("details-renamed"),
				Check: func(s *terraform.State) error {
					bu, err := acctest.APIClient(t).GetBusinessUnit(s.RootModule().Resources[group].Primary.ID)
					if err != nil {
						return err
					}
					if !reflect.DeepEqual(bu.DeploymentStages, []string{"prod"}) || !reflect.DeepEqual(bu.ContactEmails, []string{email}) {
						return fmt.Errorf("rename changed contact details: stages %v, emails kept: %t", bu.DeploymentStages, reflect.DeepEqual(bu.ContactEmails, []string{email}))
					}
					return nil
				},
			},
		},
	})
}

func TestAccBusinessUnitGroup_MemberFlipAndJoinInOneApply(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { orcasecurity.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: groupConfig("joinflip", true, "", memberUnit("x", "flip-member", false))},
			{
				Config:           groupConfig("joinflip", true, ids("x"), memberUnit("x", "flip-member", true)),
				Check:            resource.TestCheckResourceAttr(group, membersCountAttr, "1"),
				ConfigPlanChecks: emptyPlan(),
			},
		},
	})
}

func TestAccBusinessUnitGroup_MoveMemberBetweenGroupsInOneApply(t *testing.T) {
	second := "orcasecurity_business_unit_group.second"
	cfg := func(first, other string) string {
		return groupConfig("move-a", true, first, memberUnit("x", "move-member", true)) + fmt.Sprintf(`
resource "orcasecurity_business_unit_group" "second" {
  name                    = %q
  global_filter           = true
  attached_business_units = [%s]
}
`, prefix+"move-b", other)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { orcasecurity.TestAccPreCheck(t) },
		ProtoV6ProviderFactories: orcasecurity.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg(ids("x"), "")},
			{
				Config: cfg("", ids("x")),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(group, membersCountAttr, "0"),
					resource.TestCheckResourceAttr(second, membersCountAttr, "1"),
				),
				ConfigPlanChecks: emptyPlan(),
			},
			{Config: cfg(ids("x"), ""), ConfigPlanChecks: emptyPlan()},
		},
	})
}
