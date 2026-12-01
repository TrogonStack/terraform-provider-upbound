package upbound

import (
	"context"
	"errors"
	"net/http"
	"strconv"
)

type Organization struct {
	ID          string
	Name        string
	DisplayName string
}

func organizationPath(id string) (string, error) {
	value, err := strconv.ParseInt(id, 10, 64)
	if err != nil || value <= 0 || strconv.FormatInt(value, 10) != id {
		return "", errors.New("upbound organization identifier must be a positive canonical decimal number")
	}
	return path("v1", "organizations", id)
}

func (c *Client) CreateOrganization(ctx context.Context, name, displayName string) (Organization, error) {
	if _, err := path(name); err != nil {
		return Organization{}, err
	}
	var organizations []struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	if err := c.request(ctx, http.MethodGet, "/v1/organizations", nil, &organizations); err != nil {
		return Organization{}, err
	}
	if organizations == nil {
		return Organization{}, errors.New("upbound returned an invalid organization inventory")
	}
	seenIDs := map[int64]bool{}
	seenNames := map[string]bool{}
	exists := false
	for _, organization := range organizations {
		if organization.ID <= 0 || !segmentPattern.MatchString(organization.Name) || seenIDs[organization.ID] || seenNames[organization.Name] {
			return Organization{}, errors.New("upbound organization inventory is incomplete or ambiguous")
		}
		seenIDs[organization.ID] = true
		seenNames[organization.Name] = true
		exists = exists || organization.Name == name
	}
	if exists {
		return Organization{}, errors.New("organization already exists; import it before managing it with Terraform")
	}
	var created struct {
		ID int64 `json:"id"`
	}
	body := struct {
		Name        string `json:"name"`
		DisplayName string `json:"displayName"`
	}{name, displayName}
	if err := c.request(WithCreateIntent(ctx), http.MethodPost, "/v1/organizations", body, &created); err != nil {
		return Organization{}, err
	}
	if created.ID <= 0 {
		return Organization{}, errors.New("upbound organization creation returned no valid identity")
	}
	if seenIDs[created.ID] {
		return Organization{}, errors.New("upbound organization creation returned an existing identity")
	}
	identity := Organization{ID: strconv.FormatInt(created.ID, 10)}
	observed, err := c.GetOrganization(ctx, identity.ID)
	if err != nil {
		return identity, err
	}
	if observed.Name != name {
		return Organization{}, errors.New("upbound organization creation returned an unexpected identity")
	}
	return observed, nil
}

func (c *Client) GetOrganization(ctx context.Context, id string) (Organization, error) {
	resourcePath, err := organizationPath(id)
	if err != nil {
		return Organization{}, err
	}
	var observed struct {
		ID          int64   `json:"id"`
		Name        *string `json:"name"`
		DisplayName *string `json:"displayName"`
	}
	if err := c.request(ctx, http.MethodGet, resourcePath, nil, &observed); err != nil {
		return Organization{}, err
	}
	if observed.ID <= 0 || strconv.FormatInt(observed.ID, 10) != id || observed.Name == nil || !segmentPattern.MatchString(*observed.Name) || observed.DisplayName == nil {
		return Organization{}, errors.New("upbound organization response is incomplete or has an unexpected identity")
	}
	return Organization{ID: id, Name: *observed.Name, DisplayName: *observed.DisplayName}, nil
}

func (c *Client) UpdateOrganization(ctx context.Context, id, displayName string) (Organization, error) {
	resourcePath, err := organizationPath(id)
	if err != nil {
		return Organization{}, err
	}
	body := struct {
		DisplayName string `json:"displayName"`
	}{displayName}
	var response struct {
		DisplayName *string `json:"displayName"`
	}
	if err := c.request(ctx, http.MethodPut, resourcePath, body, &response); err != nil {
		return Organization{}, err
	}
	if response.DisplayName == nil || *response.DisplayName != displayName {
		return Organization{}, errors.New("upbound organization update returned an unexpected display name")
	}
	return c.GetOrganization(ctx, id)
}

func (c *Client) DeleteOrganization(ctx context.Context, id string) error {
	resourcePath, err := organizationPath(id)
	if err != nil {
		return err
	}
	return c.request(ctx, http.MethodDelete, resourcePath, nil, nil)
}
