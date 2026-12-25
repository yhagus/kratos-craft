package service

import (
	"context"
	"fmt"
	"strings"

	v1 "example.com/contract/api/probe/v1"
	"example.com/contract/internal/biz"
)

// ProbeService echoes what the transports decoded and fails on request.
type ProbeService struct {
	v1.UnimplementedProbeServiceServer
}

// Update returns the decoded request, or the failure named after "fail:".
func (*ProbeService) Update(_ context.Context, in *v1.UpdateRequest) (*v1.UpdateResponse, error) {
	if code, ok := strings.CutPrefix(in.GetName(), "fail:"); ok {
		return nil, fmt.Errorf("private policy: %w", biz.Failure(code))
	}
	return &v1.UpdateResponse{Items: []*v1.View{{Id: in.Id, Email: in.Email, NamePresent: in.Name != nil, RolesPresent: in.RoleIds != nil, Name: in.GetName()}}}, nil
}

// List returns the decoded query.
func (*ProbeService) List(_ context.Context, in *v1.ListRequest) (*v1.ListResponse, error) {
	return &v1.ListResponse{Page: in.GetPage(), Limit: in.GetLimit(), Search: in.Search}, nil
}
