package server

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"github.com/devlikeapro/gows/gows"
	"github.com/devlikeapro/gows/media"
	__ "github.com/devlikeapro/gows/proto"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func toNewsletter(n *types.NewsletterMetadata) *__.Newsletter {
	var picture string
	if n.ThreadMeta.Picture != nil {
		picture = n.ThreadMeta.Picture.URL
		if picture == "" {
			picture = n.ThreadMeta.Picture.DirectPath
		}
	}

	var preview string
	preview = n.ThreadMeta.Preview.URL
	if preview == "" {
		preview = n.ThreadMeta.Preview.DirectPath
	}
	var role string
	if n.ViewerMeta != nil {
		role = string(n.ViewerMeta.Role)
	}
	return &__.Newsletter{
		Id:              n.ID.String(),
		Name:            n.ThreadMeta.Name.Text,
		Description:     n.ThreadMeta.Description.Text,
		Invite:          n.ThreadMeta.InviteCode,
		Picture:         picture,
		Preview:         preview,
		Verified:        n.ThreadMeta.VerificationState == types.NewsletterVerificationStateVerified,
		Role:            role,
		SubscriberCount: int64(n.ThreadMeta.SubscriberCount),
	}
}

func (s *Server) GetSubscribedNewsletters(ctx context.Context, req *__.NewsletterListRequest) (*__.NewsletterList, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}
	resp, err := cli.GetSubscribedNewsletters(ctx)
	if err != nil {
		return nil, err
	}
	list := make([]*__.Newsletter, len(resp))
	for i, n := range resp {
		list[i] = toNewsletter(n)
	}
	return &__.NewsletterList{Newsletters: list}, nil
}

func (s *Server) GetNewsletterInfo(ctx context.Context, req *__.NewsletterInfoRequest) (result *__.Newsletter, err error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}
	id := req.GetId()
	var resp *types.NewsletterMetadata
	if gows.HasNewsletterSuffix(id) {
		jid, err := types.ParseJID(id)
		if err != nil {
			return nil, err
		}
		resp, err = cli.GetNewsletterInfo(ctx, jid)
	} else {
		resp, err = cli.GetNewsletterInfoWithInvite(ctx, id)
	}
	if err != nil {
		return nil, err
	}
	return toNewsletter(resp), nil
}

func (s *Server) CreateNewsletter(ctx context.Context, req *__.CreateNewsletterRequest) (*__.Newsletter, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}
	// whatsmeow requires an accepted ToS notice before creating channels.
	// Best-effort: creation works on accounts that already accepted it, so
	// a spurious TOS IQ failure must never fail the create.
	if err := cli.AcceptTOSNotice(ctx, "20601218", "5"); err != nil {
		s.log.Warnf("AcceptTOSNotice before CreateNewsletter failed (proceeding): %v", err)
	}
	params := whatsmeow.CreateNewsletterParams{
		Name:        req.GetName(),
		Description: req.GetDescription(),
		Picture:     req.GetPicture(),
	}
	resp, err := cli.CreateNewsletter(ctx, params)
	if err != nil {
		return nil, err
	}
	return toNewsletter(resp), nil

}

func (s *Server) NewsletterToggleMute(ctx context.Context, req *__.NewsletterToggleMuteRequest) (*__.Empty, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}
	jid, err := types.ParseJID(req.GetJid())
	if err != nil {
		return nil, err
	}
	if !gows.IsNewsletter(jid) {
		return nil, errors.New("invalid jid, not a newsletter")
	}
	err = cli.NewsletterToggleMute(ctx, jid, req.GetMute())
	if err != nil {
		return nil, err
	}
	return &__.Empty{}, nil
}

// NewsletterToggleFollow
func (s *Server) NewsletterToggleFollow(ctx context.Context, req *__.NewsletterToggleFollowRequest) (*__.Empty, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}
	jid, err := types.ParseJID(req.GetJid())
	if err != nil {
		return nil, err
	}
	if !gows.IsNewsletter(jid) {
		return nil, errors.New("invalid jid, not a newsletter")
	}
	if req.Follow {
		err = cli.FollowNewsletter(ctx, jid)
	} else {
		err = cli.UnfollowNewsletter(ctx, jid)
	}
	if err != nil {
		return nil, err
	}
	return &__.Empty{}, nil
}

func (s *Server) GetNewsletterMessagesByInvite(ctx context.Context, req *__.GetNewsletterMessagesByInviteRequest) (*__.Json, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}
	code := req.Invite
	params := &gows.GetNewsletterMessagesByInviteParams{
		Count: int(req.Limit),
	}
	newsletterMessages, err := cli.GetNewsletterMessagesByInvite(code, params)
	if err != nil {
		return nil, fmt.Errorf("error getting newsletter messages: %w", err)
	}
	response, err := toJson(newsletterMessages)
	if err != nil {
		return nil, fmt.Errorf("error marshaling messages: %w", err)
	}
	return response, nil
}

func (s *Server) SearchNewslettersByView(ctx context.Context, req *__.SearchNewslettersByViewRequest) (*__.NewsletterSearchPageResult, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}

	params := gows.SearchNewsletterByViewParams{
		Page: gows.SearchPageParams{
			Count:       int(req.Page.Limit),
			StartCursor: req.Page.StartCursor,
		},
		View:       req.View,
		Categories: req.Categories,
		Countries:  req.Countries,
	}
	resp, err := cli.SearchNewsletterByView(params)
	if err != nil {
		return nil, fmt.Errorf("error searching newsletters: %w", err)
	}
	result := searchResultToGrpcResponse(resp)
	return result, nil
}

func searchResultToGrpcResponse(resp *gows.SearchNewsletterResult) *__.NewsletterSearchPageResult {
	newsletters := make([]*__.Newsletter, len(resp.Newsletters))
	for i, n := range resp.Newsletters {
		newsletters[i] = toNewsletter(n)
	}
	page := &__.SearchPageResult{
		StartCursor:     resp.Page.StartCursor,
		EndCursor:       resp.Page.EndCursor,
		HasNextPage:     resp.Page.HasNextPage,
		HasPreviousPage: resp.Page.HasPreviousPage,
	}
	result := &__.NewsletterSearchPageResult{
		Newsletters: &__.NewsletterList{Newsletters: newsletters},
		Page:        page,
	}
	return result
}

func parseNewsletterJID(jidStr string) (types.JID, error) {
	jid, err := types.ParseJID(jidStr)
	if err != nil {
		return jid, status.Errorf(codes.InvalidArgument, "invalid jid: %v", err)
	}
	if !gows.IsNewsletter(jid) {
		return jid, status.Error(codes.InvalidArgument, "invalid jid, not a newsletter")
	}
	return jid, nil
}

// resolveNewsletterUpdate maps an UpdateNewsletterRequest onto a
// gows.NewsletterUpdate. Presence comes from the proto3 optional fields;
// picture bytes are processed via media.ProfilePicture (same helper as
// SetGroupPicture) and base64-encoded for the Mex updates payload.
// Pure function, unit-tested.
func resolveNewsletterUpdate(req *__.UpdateNewsletterRequest) (gows.NewsletterUpdate, error) {
	var update gows.NewsletterUpdate
	if req.Name != nil {
		update.Name = req.Name
	}
	if req.Description != nil {
		update.Description = req.Description
	}
	hasPicture := req.Picture != nil
	if hasPicture && req.GetRemovePicture() {
		return update, status.Error(codes.InvalidArgument, "picture and remove_picture are mutually exclusive")
	}
	if hasPicture {
		processed, err := media.ProfilePicture(req.Picture)
		if err != nil {
			return update, status.Errorf(codes.InvalidArgument, "failed to process picture: %v", err)
		}
		encoded := base64.StdEncoding.EncodeToString(processed)
		update.PictureBase64 = &encoded
	} else if req.GetRemovePicture() {
		update.RemovePicture = true
	}
	if update.Name == nil && update.Description == nil && update.PictureBase64 == nil && !update.RemovePicture {
		return update, status.Error(codes.InvalidArgument, "no update field set")
	}
	return update, nil
}

func (s *Server) DeleteNewsletter(ctx context.Context, req *__.JidRequest) (*__.Empty, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}
	jid, err := parseNewsletterJID(req.GetJid())
	if err != nil {
		return nil, err
	}
	if err := cli.DeleteNewsletter(ctx, jid); err != nil {
		return nil, err
	}
	return &__.Empty{}, nil
}

func (s *Server) UpdateNewsletter(ctx context.Context, req *__.UpdateNewsletterRequest) (*__.Newsletter, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}
	jid, err := parseNewsletterJID(req.GetJid())
	if err != nil {
		return nil, err
	}
	update, err := resolveNewsletterUpdate(req)
	if err != nil {
		return nil, err
	}
	if err := cli.UpdateNewsletter(ctx, jid, update); err != nil {
		return nil, err
	}
	// Re-fetch instead of trusting the mutation output shape, which is
	// volatile across doc IDs and stacks.
	meta, err := cli.GetNewsletterInfo(ctx, jid)
	if err != nil {
		return nil, err
	}
	return toNewsletter(meta), nil
}

func (s *Server) SearchNewslettersByText(ctx context.Context, req *__.SearchNewslettersByTextRequest) (*__.NewsletterSearchPageResult, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}

	params := gows.SearchNewsletterByTextParams{
		Page: gows.SearchPageParams{
			Count:       int(req.Page.Limit),
			StartCursor: req.Page.StartCursor,
		},
		Text:       req.Text,
		Categories: req.Categories,
	}
	resp, err := cli.SearchNewsletterByText(params)
	if err != nil {
		return nil, fmt.Errorf("error searching newsletters: %w", err)
	}
	result := searchResultToGrpcResponse(resp)
	return result, nil
}
