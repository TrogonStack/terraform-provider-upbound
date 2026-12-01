package upbound

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
)

type HumanMember struct {
	UserID int64
	Role   string
}

type humanMembershipMutationError struct{ cause error }

func (e *humanMembershipMutationError) Error() string { return e.cause.Error() }
func (e *humanMembershipMutationError) Unwrap() error { return e.cause }
func IsHumanMembershipMutationApplied(err error) bool {
	var applied *humanMembershipMutationError
	return errors.As(err, &applied)
}

type humanMemberResponse struct {
	User struct {
		ID int64 `json:"id"`
	} `json:"user"`
	Permission     string `json:"permission"`
	TeamPermission string `json:"teamPermission"`
}

func validHumanRole(role string) bool { return role == "owner" || role == "member" }

func humanMemberIdentifier(userID int64) (string, error) {
	if userID <= 0 {
		return "", errors.New("upbound user identifier must be positive")
	}
	return strconv.FormatInt(userID, 10), nil
}

func (c *Client) listHumanMembers(ctx context.Context, resourcePath string, team bool) ([]HumanMember, error) {
	var response []humanMemberResponse
	if err := c.request(ctx, http.MethodGet, resourcePath, nil, &response); err != nil {
		if IsNotFound(err) {
			return nil, errors.New("upbound member inventory unavailable; membership absence is unknown")
		}
		return nil, err
	}
	if response == nil {
		return nil, errors.New("upbound returned an invalid member inventory")
	}
	seen := make(map[int64]bool, len(response))
	members := make([]HumanMember, 0, len(response))
	for _, entry := range response {
		role := entry.Permission
		if team {
			role = entry.TeamPermission
		}
		if entry.User.ID <= 0 || !validHumanRole(role) || seen[entry.User.ID] {
			return nil, errors.New("upbound returned an incomplete or ambiguous member inventory")
		}
		seen[entry.User.ID] = true
		members = append(members, HumanMember{UserID: entry.User.ID, Role: role})
	}
	return members, nil
}

func findHumanMember(members []HumanMember, userID int64) (HumanMember, error) {
	for _, member := range members {
		if member.UserID == userID {
			return member, nil
		}
	}
	return HumanMember{}, &APIError{StatusCode: http.StatusNotFound, Operation: http.MethodGet}
}

func memberInventoryPath(memberPath string) string {
	return memberPath[:strings.LastIndex(memberPath, "/")]
}

func (c *Client) humanMemberFromList(ctx context.Context, memberPath string, userID int64, team bool) (HumanMember, error) {
	members, err := c.listHumanMembers(ctx, memberInventoryPath(memberPath), team)
	if err != nil {
		return HumanMember{}, err
	}
	return findHumanMember(members, userID)
}

func (c *Client) checkOrganizationMemberChange(ctx context.Context, memberPath string, userID int64, removesOwnership bool) error {
	members, err := c.listHumanMembers(ctx, memberInventoryPath(memberPath), false)
	if err != nil {
		return err
	}
	member, err := findHumanMember(members, userID)
	if err != nil {
		return err
	}
	owners := 0
	for _, entry := range members {
		if entry.Role == "owner" {
			owners++
		}
	}
	if removesOwnership && member.Role == "owner" && owners <= 1 {
		return errors.New("upbound cannot remove or demote the last organization owner")
	}
	return nil
}

func (c *Client) organizationMemberPath(ctx context.Context, organization string, userID int64) (string, error) {
	user, err := humanMemberIdentifier(userID)
	if err != nil {
		return "", err
	}
	organizationID, err := c.organizationID(ctx, organization)
	if err != nil {
		return "", err
	}
	return path("v1", "organizations", strconv.FormatInt(organizationID, 10), "members", user)
}

func (c *Client) GetOrganizationMember(ctx context.Context, organization string, userID int64) (HumanMember, error) {
	memberPath, err := c.organizationMemberPath(ctx, organization, userID)
	if err != nil {
		return HumanMember{}, err
	}
	return c.humanMemberFromList(ctx, memberPath, userID, false)
}

func (c *Client) putHumanMember(ctx context.Context, memberPath string, userID int64, role string, team bool) error {
	if !validHumanRole(role) {
		return errors.New("upbound membership permission must be owner or member")
	}
	var response humanMemberResponse
	body := struct {
		Permission string `json:"permission"`
	}{role}
	if err := c.request(ctx, http.MethodPut, memberPath, body, &response); err != nil {
		var successful *SuccessfulResponseError
		if errors.As(err, &successful) && successful.Operation == http.MethodPut && successful.StatusCode >= 200 && successful.StatusCode < 300 {
			return &humanMembershipMutationError{cause: err}
		}
		return err
	}
	observed := response.Permission
	if team {
		observed = response.TeamPermission
	}
	if response.User.ID != userID || observed != role {
		return &humanMembershipMutationError{cause: errors.New("upbound membership response has an unexpected identity or permission")}
	}
	return nil
}

func (c *Client) PutOrganizationMember(ctx context.Context, organization string, userID int64, role string) error {
	if !validHumanRole(role) {
		return errors.New("upbound membership permission must be owner or member")
	}
	memberPath, err := c.organizationMemberPath(ctx, organization, userID)
	if err != nil {
		return err
	}
	if err := c.checkOrganizationMemberChange(ctx, memberPath, userID, role != "owner"); err != nil {
		return err
	}
	return c.putHumanMember(ctx, memberPath, userID, role, false)
}

func (c *Client) DeleteOrganizationMember(ctx context.Context, organization string, userID int64) error {
	memberPath, err := c.organizationMemberPath(ctx, organization, userID)
	if err != nil {
		return err
	}
	if err := c.checkOrganizationMemberChange(ctx, memberPath, userID, true); err != nil {
		if IsNotFound(err) {
			return nil
		}
		return err
	}
	return c.request(ctx, http.MethodDelete, memberPath, nil, nil)
}

func (c *Client) teamMemberPath(ctx context.Context, organization, teamID string, userID int64) (string, error) {
	user, err := humanMemberIdentifier(userID)
	if err != nil {
		return "", err
	}
	if _, err := c.GetTeam(ctx, organization, teamID); err != nil {
		return "", err
	}
	return path("v1", "teams", teamID, "members", user)
}

func (c *Client) GetTeamMember(ctx context.Context, organization, teamID string, userID int64) (HumanMember, error) {
	memberPath, err := c.teamMemberPath(ctx, organization, teamID, userID)
	if err != nil {
		return HumanMember{}, err
	}
	return c.humanMemberFromList(ctx, memberPath, userID, true)
}

func (c *Client) PutTeamMember(ctx context.Context, organization, teamID string, userID int64, role string) error {
	if !validHumanRole(role) {
		return errors.New("upbound membership permission must be owner or member")
	}
	memberPath, err := c.teamMemberPath(ctx, organization, teamID, userID)
	if err != nil {
		return err
	}
	if _, err := c.GetOrganizationMember(ctx, organization, userID); err != nil {
		return err
	}
	return c.putHumanMember(ctx, memberPath, userID, role, true)
}

func (c *Client) DeleteTeamMember(ctx context.Context, organization, teamID string, userID int64) error {
	memberPath, err := c.teamMemberPath(ctx, organization, teamID, userID)
	if err != nil {
		return err
	}
	return c.request(ctx, http.MethodDelete, memberPath, nil, nil)
}
