package upbound

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
)

type Repository struct {
	ID            int64
	Name          string
	Public        bool
	Publish       bool
	PublishPolicy string
}

type Team struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	OrganizationID int64  `json:"organizationId"`
}

type Robot struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Description    string `json:"description"`
	OrganizationID int64  `json:"-"`
}

type RepositoryPermission struct {
	Role string
}

var segmentPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,252}$`)

func path(parts ...string) (string, error) {
	result := ""
	for _, part := range parts {
		if !segmentPattern.MatchString(part) {
			return "", errors.New("upbound identifier must be a nonempty path segment")
		}
		result += "/" + url.PathEscape(part)
	}
	return result, nil
}

func (c *Client) GetRepository(ctx context.Context, organization, name string) (Repository, error) {
	resourcePath, err := path("v1", "repositories", organization, name)
	if err != nil {
		return Repository{}, err
	}
	var response struct {
		ID            int64   `json:"repositoryId"`
		Name          string  `json:"name"`
		Public        *bool   `json:"public"`
		PublishPolicy *string `json:"publishPolicy"`
	}
	if err := c.request(ctx, http.MethodGet, resourcePath, nil, &response); err != nil {
		return Repository{}, err
	}
	if response.ID <= 0 || response.Name != name || response.Public == nil || response.PublishPolicy == nil {
		return Repository{}, errors.New("upbound repository response is incomplete or has an unexpected identity")
	}
	if *response.PublishPolicy != "publish" && *response.PublishPolicy != "draft" {
		return Repository{}, errors.New("upbound repository has an unsupported publication policy")
	}
	return Repository{ID: response.ID, Name: response.Name, Public: *response.Public, Publish: *response.PublishPolicy == "publish", PublishPolicy: *response.PublishPolicy}, nil
}

func (c *Client) PutRepository(ctx context.Context, organization, name string, public, publish bool) error {
	resourcePath, err := path("v1", "repositories", organization, name)
	if err != nil {
		return err
	}
	body := struct {
		Public  bool `json:"public"`
		Publish bool `json:"publish"`
	}{public, publish}
	return c.request(ctx, http.MethodPut, resourcePath, body, nil)
}

func (c *Client) DeleteRepository(ctx context.Context, organization, name string) error {
	resourcePath, err := path("v1", "repositories", organization, name)
	if err != nil {
		return err
	}
	return c.request(ctx, http.MethodDelete, resourcePath, nil, nil)
}

func (c *Client) organizationID(ctx context.Context, name string) (int64, error) {
	if _, err := path(name); err != nil {
		return 0, err
	}
	var organizations []struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	if err := c.request(ctx, http.MethodGet, "/v1/organizations", nil, &organizations); err != nil {
		if IsNotFound(err) {
			return 0, errors.New("upbound organization lookup failed (HTTP 404); managed object absence is unknown")
		}
		return 0, err
	}
	if organizations == nil {
		return 0, errors.New("upbound returned an invalid organization list")
	}
	var found int64
	for _, organization := range organizations {
		if organization.Name == name {
			if organization.ID <= 0 || found != 0 {
				return 0, errors.New("upbound organization identity is invalid or ambiguous")
			}
			found = organization.ID
		}
	}
	if found == 0 {
		return 0, errors.New("configured Upbound organization is not accessible")
	}
	return found, nil
}

func (c *Client) CreateTeam(ctx context.Context, organization, name string) (Team, error) {
	organizationID, err := c.organizationID(ctx, organization)
	if err != nil {
		return Team{}, err
	}
	if name == "" {
		return Team{}, errors.New("upbound team name is required")
	}
	body := struct {
		Name           string `json:"name"`
		OrganizationID int64  `json:"organizationId"`
	}{name, organizationID}
	var created Team
	if err := c.request(ctx, http.MethodPost, "/v1/teams", body, &created); err != nil {
		return Team{}, err
	}
	if created.ID == "" {
		return Team{}, errors.New("upbound team creation returned no identity")
	}
	observed, err := c.GetTeam(ctx, organization, created.ID)
	if err != nil {
		return Team{ID: created.ID}, err
	}
	return observed, nil
}

func (c *Client) GetTeam(ctx context.Context, organization, id string) (Team, error) {
	resourcePath, err := path("v1", "teams", id)
	if err != nil {
		return Team{}, err
	}
	organizationID, err := c.organizationID(ctx, organization)
	if err != nil {
		return Team{}, err
	}
	var team Team
	if err := c.request(ctx, http.MethodGet, resourcePath, nil, &team); err != nil {
		return Team{}, err
	}
	if team.ID != id || team.Name == "" || team.OrganizationID != organizationID {
		return Team{}, errors.New("upbound team response does not match the requested identity and organization")
	}
	return team, nil
}

func (c *Client) DeleteTeam(ctx context.Context, id string) error {
	resourcePath, err := path("v1", "teams", id)
	if err != nil {
		return err
	}
	return c.request(ctx, http.MethodDelete, resourcePath, nil, nil)
}

type identifier struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

type robotResponse struct {
	Data struct {
		Type          string `json:"type"`
		ID            string `json:"id"`
		Relationships struct {
			Teams *struct {
				Data *[]identifier `json:"data"`
			} `json:"teams"`
		} `json:"relationships"`
	} `json:"data"`
}

func (c *Client) CreateRobot(ctx context.Context, organization, name, description string) (Robot, error) {
	organizationID, err := c.organizationID(ctx, organization)
	if err != nil {
		return Robot{}, err
	}
	if name == "" {
		return Robot{}, errors.New("upbound robot name is required")
	}
	body := struct {
		Data struct {
			Type       string `json:"type"`
			Attributes struct {
				Name        string `json:"name"`
				Description string `json:"description"`
			} `json:"attributes"`
			Relationships struct {
				Organization struct {
					Data identifier `json:"data"`
				} `json:"organization"`
			} `json:"relationships"`
		} `json:"data"`
	}{}
	body.Data.Type = "robots"
	body.Data.Attributes.Name = name
	body.Data.Attributes.Description = description
	body.Data.Relationships.Organization.Data = identifier{Type: "organization", ID: strconv.FormatInt(organizationID, 10)}
	var created robotResponse
	if err := c.request(ctx, http.MethodPost, "/v2/robots", body, &created); err != nil {
		return Robot{}, err
	}
	if created.Data.Type != "robots" || created.Data.ID == "" {
		return Robot{}, errors.New("upbound robot creation returned no valid identity")
	}
	observed, err := c.GetRobot(ctx, organization, created.Data.ID)
	if err != nil {
		return Robot{ID: created.Data.ID}, err
	}
	return observed, nil
}

func (c *Client) GetRobot(ctx context.Context, organization, id string) (Robot, error) {
	resourcePath, err := path("v2", "robots", id)
	if err != nil {
		return Robot{}, err
	}
	organizationID, err := c.organizationID(ctx, organization)
	if err != nil {
		return Robot{}, err
	}
	var response robotResponse
	if err := c.request(ctx, http.MethodGet, resourcePath, nil, &response); err != nil {
		return Robot{}, err
	}
	if response.Data.ID != id || response.Data.Type != "robots" {
		return Robot{}, errors.New("upbound robot response has an unexpected identity")
	}
	var robots []Robot
	resourcePath = fmt.Sprintf("/v1/organizations/%d/robots", organizationID)
	if err := c.request(ctx, http.MethodGet, resourcePath, nil, &robots); err != nil {
		if IsNotFound(err) {
			return Robot{}, errors.New("unable to verify Upbound robot organization membership")
		}
		return Robot{}, err
	}
	if robots == nil {
		return Robot{}, errors.New("upbound returned an invalid organization robot list")
	}
	for _, robot := range robots {
		if robot.ID == id {
			if robot.Name == "" {
				return Robot{}, errors.New("upbound returned incomplete robot metadata")
			}
			robot.OrganizationID = organizationID
			return robot, nil
		}
	}
	return Robot{}, errors.New("upbound robot does not belong to the configured organization")
}

func (c *Client) DeleteRobot(ctx context.Context, id string) error {
	resourcePath, err := path("v2", "robots", id)
	if err != nil {
		return err
	}
	return c.request(ctx, http.MethodDelete, resourcePath, nil, nil)
}

func (c *Client) HasRobotTeamMembership(ctx context.Context, robotID, teamID string) (bool, error) {
	resourcePath, err := path("v2", "robots", robotID)
	if err != nil {
		return false, err
	}
	if _, err := path(teamID); err != nil {
		return false, err
	}
	var response robotResponse
	if err := c.request(ctx, http.MethodGet, resourcePath, nil, &response); err != nil {
		return false, err
	}
	if response.Data.ID != robotID || response.Data.Type != "robots" || response.Data.Relationships.Teams == nil || response.Data.Relationships.Teams.Data == nil {
		return false, errors.New("upbound robot response has no valid team relationships")
	}
	found := false
	for _, team := range *response.Data.Relationships.Teams.Data {
		if _, err := path(team.ID); err != nil || team.Type != "teams" {
			return false, errors.New("upbound robot has an invalid team relationship")
		}
		found = found || team.ID == teamID
	}
	return found, nil
}

func (c *Client) mutateRobotTeamMembership(ctx context.Context, method, robotID, teamID string) error {
	resourcePath, err := path("v2", "robots", robotID, "relationships", "teams")
	if err != nil {
		return err
	}
	if _, err := path(teamID); err != nil {
		return err
	}
	body := struct {
		Data []identifier `json:"data"`
	}{Data: []identifier{{Type: "teams", ID: teamID}}}
	return c.request(ctx, method, resourcePath, body, nil)
}

func (c *Client) AddRobotTeamMembership(ctx context.Context, robotID, teamID string) error {
	return c.mutateRobotTeamMembership(ctx, http.MethodPost, robotID, teamID)
}

func (c *Client) DeleteRobotTeamMembership(ctx context.Context, robotID, teamID string) error {
	return c.mutateRobotTeamMembership(ctx, http.MethodDelete, robotID, teamID)
}

func validRole(role string) bool {
	return role == "read" || role == "write" || role == "admin" || role == "view"
}

func (c *Client) GetRepositoryPermission(ctx context.Context, organization, teamID, repository string) (RepositoryPermission, error) {
	resourcePath, err := path("v1", "repoPermissions", organization, "teams", teamID)
	if err != nil {
		return RepositoryPermission{}, err
	}
	if _, err := path(repository); err != nil {
		return RepositoryPermission{}, err
	}
	seen := map[string]bool{}
	found := RepositoryPermission{}
	total := -1
	for page := 0; page < 1000; page++ {
		var response struct {
			Permissions *[]struct {
				TeamID     string `json:"teamId"`
				Repository string `json:"repositoryName"`
				Privilege  string `json:"privilege"`
			} `json:"permissions"`
			Page  *int `json:"page"`
			Size  *int `json:"size"`
			Count *int `json:"count"`
		}
		query := url.Values{"page": {strconv.Itoa(page)}, "size": {"100"}}
		if err := c.request(ctx, http.MethodGet, resourcePath+"?"+query.Encode(), nil, &response); err != nil {
			if IsNotFound(err) {
				return RepositoryPermission{}, &APIError{StatusCode: http.StatusNotFound, Operation: "permission inventory read"}
			}
			return RepositoryPermission{}, err
		}
		if response.Permissions == nil || response.Page == nil || *response.Page != page || response.Size == nil || *response.Size < 0 || response.Count == nil || *response.Count < 0 || len(*response.Permissions) > *response.Size {
			return RepositoryPermission{}, errors.New("upbound returned invalid permission pagination metadata")
		}
		if total < 0 {
			total = *response.Count
		} else if total != *response.Count {
			return RepositoryPermission{}, errors.New("upbound permission list changed during refresh")
		}
		for _, permission := range *response.Permissions {
			if permission.TeamID != teamID || permission.Repository == "" || !validRole(permission.Privilege) || seen[permission.Repository] {
				return RepositoryPermission{}, errors.New("upbound returned invalid or repeated repository permissions")
			}
			seen[permission.Repository] = true
			if permission.Repository == repository {
				found.Role = permission.Privilege
			}
		}
		if len(seen) == total {
			if found.Role == "" {
				return RepositoryPermission{}, &APIError{StatusCode: http.StatusNotFound, Operation: "permission lookup"}
			}
			return found, nil
		}
		if len(seen) > total || len(*response.Permissions) == 0 || *response.Size == 0 {
			return RepositoryPermission{}, errors.New("upbound returned an incomplete repository permission list")
		}
	}
	return RepositoryPermission{}, errors.New("upbound repository permission pagination limit reached")
}

func (c *Client) PutRepositoryPermission(ctx context.Context, organization, teamID, repository, role string) error {
	resourcePath, err := path("v1", "repoPermissions", organization, "teams", teamID, repository)
	if err != nil {
		return err
	}
	if !validRole(role) {
		return errors.New("upbound repository permission role must be read, write, admin or view")
	}
	body := struct {
		Permission string `json:"permission"`
	}{role}
	return c.request(ctx, http.MethodPut, resourcePath, body, nil)
}

func (c *Client) DeleteRepositoryPermission(ctx context.Context, organization, teamID, repository string) error {
	resourcePath, err := path("v1", "repoPermissions", organization, "teams", teamID, repository)
	if err != nil {
		return err
	}
	return c.request(ctx, http.MethodDelete, resourcePath, nil, nil)
}
