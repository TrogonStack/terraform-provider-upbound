package upbound

import (
	"context"
	"errors"
	"net/http"
)

const DefaultEndpoint = "https://api.upbound.io"

type Config struct {
	Token      string
	Endpoint   string
	HTTPClient *http.Client
}

type Client struct{}

type Repository struct {
	ID            int64
	Name          string
	Public        bool
	Publish       bool
	PublishPolicy string
}

type Team struct {
	ID             string
	Name           string
	OrganizationID int64
}

type Robot struct {
	ID             string
	Name           string
	Description    string
	OrganizationID int64
}

type RepositoryPermission struct {
	Role string
}

var errPending = errors.New("client behavior is not implemented")

func NewClient(Config) (*Client, error) { return &Client{}, nil }
func IsNotFound(error) bool             { return false }
func (*Client) GetRepository(context.Context, string, string) (Repository, error) {
	return Repository{}, errPending
}
func (*Client) PutRepository(context.Context, string, string, bool, bool) error { return errPending }
func (*Client) DeleteRepository(context.Context, string, string) error          { return errPending }
func (*Client) CreateTeam(context.Context, string, string) (Team, error) {
	return Team{}, errPending
}
func (*Client) GetTeam(context.Context, string, string) (Team, error) {
	return Team{}, errPending
}
func (*Client) DeleteTeam(context.Context, string) error { return errPending }
func (*Client) CreateRobot(context.Context, string, string, string) (Robot, error) {
	return Robot{}, errPending
}
func (*Client) GetRobot(context.Context, string, string) (Robot, error) {
	return Robot{}, errPending
}
func (*Client) DeleteRobot(context.Context, string) error { return errPending }
func (*Client) HasRobotTeamMembership(context.Context, string, string) (bool, error) {
	return false, errPending
}
func (*Client) AddRobotTeamMembership(context.Context, string, string) error    { return errPending }
func (*Client) DeleteRobotTeamMembership(context.Context, string, string) error { return errPending }
func (*Client) GetRepositoryPermission(context.Context, string, string, string) (RepositoryPermission, error) {
	return RepositoryPermission{}, errPending
}
func (*Client) PutRepositoryPermission(context.Context, string, string, string, string) error {
	return errPending
}
func (*Client) DeleteRepositoryPermission(context.Context, string, string, string) error {
	return errPending
}
