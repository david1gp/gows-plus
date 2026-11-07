package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/devlikeapro/gows/gows"
	"github.com/devlikeapro/gows/media"
	__ "github.com/devlikeapro/gows/proto"
	"github.com/devlikeapro/gows/storage"
	"go.mau.fi/whatsmeow"
	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/types"
)

func (s *Server) GetGroups(ctx context.Context, req *__.Session) (*__.JsonList, error) {
	cli, err := s.Sm.Get(req.GetId())
	if err != nil {
		return nil, err
	}
	sort := storage.Sort{Field: "id", Order: storage.SortAsc}
	groups, err := cli.Storage.Groups.GetAllGroups(sort, storage.Pagination{})
	if err != nil {
		return nil, err
	}
	return toJsonList(groups)
}

func (s *Server) FetchGroups(ctx context.Context, req *__.Session) (*__.Empty, error) {
	cli, err := s.Sm.Get(req.GetId())
	if err != nil {
		return nil, err
	}
	err = cli.Storage.Groups.FetchGroups(true)
	if err != nil {
		return nil, err
	}
	return &__.Empty{}, nil
}

func (s *Server) GetGroupInfo(ctx context.Context, req *__.JidRequest) (*__.Json, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}
	jid, err := types.ParseJID(req.GetJid())
	if err != nil {
		return nil, err
	}
	info, err := cli.Storage.Groups.GetGroup(jid)
	if err != nil {
		return nil, err
	}
	return toJson(info)
}

// communityCreateVariant selects the child set of the raw community create stanza.
type communityCreateVariant int

const (
	// communityCreateFull is the Baileys-exact official shape: description +
	// parent + allow_non_admin_sub_group_creation + create_general_chat.
	communityCreateFull communityCreateVariant = iota
	// communityCreateMinimal is the minimal WA-Web shape: parent +
	// create_general_chat only.
	communityCreateMinimal
)

// buildCommunityCreateNode builds the official-shape community create stanza
// (tag "create") as a pure function for unit tests. The official path seeds no
// participants, member mode, or ephemeral nodes in-stanza; participants are
// added post-create via UpdateGroupParticipants when requested.
func buildCommunityCreateNode(name string, descriptionID string, variant communityCreateVariant) waBinary.Node {
	var children []waBinary.Node
	if variant == communityCreateFull {
		// Empty description: id only, no body child (Baileys omits the body
		// node when the description is empty).
		children = append(children, waBinary.Node{
			Tag:   "description",
			Attrs: waBinary.Attrs{"id": descriptionID},
		})
	}
	children = append(children, waBinary.Node{
		Tag:   "parent",
		Attrs: waBinary.Attrs{"default_membership_approval_mode": "request_required"},
	})
	if variant == communityCreateFull {
		children = append(children, waBinary.Node{Tag: "allow_non_admin_sub_group_creation"})
	}
	children = append(children, waBinary.Node{Tag: "create_general_chat"})
	return waBinary.Node{
		Tag:     "create",
		Attrs:   waBinary.Attrs{"subject": name},
		Content: children,
	}
}

// generateCommunityDescriptionID returns a 12-char upper-case hex id for the
// community description node (Baileys uses generateMessageID()[:12]).
func generateCommunityDescriptionID() (string, error) {
	var buf [6]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("failed to generate community description id: %w", err)
	}
	return strings.ToUpper(hex.EncodeToString(buf[:])), nil
}

// createCommunityRaw creates a community via a raw official-shape IQ stanza,
// bypassing whatsmeow's typed CreateGroup (whose parent shape the server
// rejects with 400, downgrades, or mangles). Plain and linked-subgroup
// creates keep the whatsmeow CreateGroup path untouched.
func (s *Server) createCommunityRaw(ctx context.Context, cli *gows.GoWS, req *__.CreateGroupRequest) (*__.Json, error) {
	jids := make([]types.JID, 0, len(req.Participants))
	for ind, j := range req.Participants {
		jid, err := types.ParseJID(j)
		if err != nil {
			return nil, fmt.Errorf("failed to parse JID at index %d (%s): %w", ind, j, err)
		}
		jids = append(jids, jid)
	}
	descriptionID, err := generateCommunityDescriptionID()
	if err != nil {
		return nil, err
	}
	node := buildCommunityCreateNode(req.GetName(), descriptionID, communityCreateMinimal)
	resp, err := cli.DangerousInternals().SendIQ(ctx, whatsmeow.DangerousInfoQuery{
		Namespace: "w:g2",
		Type:      whatsmeow.DangerousInfoQueryType("set"),
		To:        types.GroupServerJID,
		Content:   []waBinary.Node{node},
	})
	if err != nil {
		return nil, err
	}
	groupNode, ok := resp.GetOptionalChildByTag("group")
	if !ok {
		return nil, fmt.Errorf("response to community create is missing group node")
	}
	id, _ := groupNode.Attrs["id"].(string)
	if id == "" {
		return nil, fmt.Errorf("community create response group node is missing id attr")
	}
	communityJID := types.NewJID(id, types.GroupServer)
	group, err := cli.GetGroupInfo(ctx, communityJID)
	if err != nil {
		// Fallback: WAHA passes this JSON through, and the waha-client
		// normalizer needs JID/Name/IsParent. This minimal GroupInfo carries
		// the same Go field names as a full whatsmeow GroupInfo marshaling,
		// so the downstream mapping sees identical keys.
		group = &types.GroupInfo{}
		group.JID = communityJID
		group.Name = req.GetName()
		group.IsParent = true
		group.DefaultMembershipApprovalMode = "request_required"
	}
	if len(jids) > 0 {
		if _, err := cli.UpdateGroupParticipants(ctx, communityJID, jids, whatsmeow.ParticipantChangeAdd); err != nil {
			return nil, err
		}
	}
	return toJson(group)
}

func (s *Server) CreateGroup(ctx context.Context, req *__.CreateGroupRequest) (*__.Json, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}
	if req.GetIsParent() {
		return s.createCommunityRaw(ctx, cli, req)
	}
	jids := make([]types.JID, 0, len(req.Participants))
	for ind, j := range req.Participants {
		jid, err := types.ParseJID(j)
		if err != nil {
			return nil, fmt.Errorf("failed to parse JID at index %d (%s): %w", ind, j, err)
		}
		jids = append(jids, jid)
	}

	request := whatsmeow.ReqCreateGroup{
		Name:         req.Name,
		Participants: jids,
	}
	request.IsParent = req.GetIsParent()
	if req.GetLinkedParentJid() != "" {
		parentJID, err := types.ParseJID(req.GetLinkedParentJid())
		if err != nil {
			return nil, err
		}
		request.LinkedParentJID = parentJID
	}
	group, err := cli.CreateGroup(ctx, request)
	if err != nil {
		return nil, err
	}
	return toJson(group)
}

func (s *Server) LeaveGroup(ctx context.Context, req *__.JidRequest) (*__.Empty, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}
	jid, err := types.ParseJID(req.GetJid())
	if err != nil {
		return nil, err
	}
	err = cli.LeaveGroup(ctx, jid)
	if err != nil {
		return nil, err
	}
	return &__.Empty{}, nil
}

func (s *Server) GetGroupInviteLink(ctx context.Context, req *__.JidRequest) (*__.OptionalString, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}
	jid, err := types.ParseJID(req.GetJid())
	if err != nil {
		return nil, err
	}
	link, err := cli.GetGroupInviteLink(ctx, jid, false)
	if err != nil {
		return nil, err
	}
	return &__.OptionalString{Value: link}, nil
}

func (s *Server) RevokeGroupInviteLink(ctx context.Context, req *__.JidRequest) (*__.OptionalString, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}
	jid, err := types.ParseJID(req.GetJid())
	if err != nil {
		return nil, err
	}
	link, err := cli.GetGroupInviteLink(ctx, jid, false)
	if err != nil {
		return nil, err
	}
	return &__.OptionalString{Value: link}, nil
}

func (s *Server) GetGroupInfoFromLink(ctx context.Context, req *__.GroupCodeRequest) (*__.Json, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}
	info, err := cli.GetGroupInfoFromLink(ctx, req.GetCode())
	if err != nil {
		return nil, err
	}
	return toJson(info)
}

func (s *Server) JoinGroupWithLink(ctx context.Context, req *__.GroupCodeRequest) (*__.Json, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}
	jid, err := cli.JoinGroupWithLink(ctx, req.GetCode())
	if err != nil {
		return nil, err
	}
	resp := make(map[string]interface{})
	resp["jid"] = jid
	return toJson(resp)
}

func (s *Server) SetGroupName(ctx context.Context, req *__.JidStringRequest) (*__.Empty, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}
	jid, err := types.ParseJID(req.GetJid())
	if err != nil {
		return nil, err
	}
	err = cli.SetGroupName(ctx, jid, req.GetValue())
	if err != nil {
		return nil, err
	}
	return &__.Empty{}, nil
}

func (s *Server) SetGroupDescription(ctx context.Context, req *__.JidStringRequest) (*__.Empty, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}
	jid, err := types.ParseJID(req.GetJid())
	if err != nil {
		return nil, err
	}
	prevTopicId := ""
	group, err := cli.GetGroupInfo(ctx, jid)
	if err != nil {
		return nil, fmt.Errorf("failed to get group info: %w", err)
	}
	prevTopicId = group.TopicID
	err = cli.SetGroupDescription(ctx, jid, req.GetValue(), prevTopicId)
	if err != nil {
		return nil, err
	}
	return &__.Empty{}, nil
}

func (s *Server) SetGroupPicture(ctx context.Context, req *__.SetPictureRequest) (*__.Empty, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}
	jid, err := types.ParseJID(req.GetJid())
	if err != nil {
		return nil, err
	}
	content := req.Picture
	var picture []byte
	if len(content) != 0 {
		picture, err = media.ProfilePicture(req.Picture)
		if err != nil {
			return nil, err
		}
	}
	_, err = cli.SetGroupPhoto(ctx, jid, picture)
	if err != nil {
		return nil, err
	}
	return &__.Empty{}, nil
}

func (s *Server) SetGroupLocked(ctx context.Context, req *__.JidBoolRequest) (*__.Empty, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}
	jid, err := types.ParseJID(req.GetJid())
	if err != nil {
		return nil, err
	}
	err = cli.SetGroupLocked(ctx, jid, req.GetValue())
	if err != nil {
		return nil, err
	}
	return &__.Empty{}, nil
}

func (s *Server) SetGroupAnnounce(ctx context.Context, req *__.JidBoolRequest) (*__.Empty, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}
	jid, err := types.ParseJID(req.GetJid())
	if err != nil {
		return nil, err
	}
	err = cli.SetGroupAnnounce(ctx, jid, req.GetValue())
	if err != nil {
		return nil, err
	}
	return &__.Empty{}, nil
}

func (s *Server) SetGroupMemberAddMode(ctx context.Context, req *__.JidBoolRequest) (*__.Empty, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}
	jid, err := types.ParseJID(req.GetJid())
	if err != nil {
		return nil, err
	}
	mode := types.GroupMemberAddModeAdmin
	if req.GetValue() {
		mode = types.GroupMemberAddModeAllMember
	}
	err = cli.SetGroupMemberAddMode(ctx, jid, mode)
	if err != nil {
		return nil, err
	}
	return &__.Empty{}, nil
}

func (s *Server) SetGroupMemberShareHistoryMode(ctx context.Context, req *__.JidBoolRequest) (*__.Empty, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}
	jid, err := types.ParseJID(req.GetJid())
	if err != nil {
		return nil, err
	}
	mode := types.GroupMemberShareHistoryModeAdmin
	if req.GetValue() {
		mode = types.GroupMemberShareHistoryModeAllMember
	}
	err = cli.SetGroupMemberShareHistoryMode(ctx, jid, mode)
	if err != nil {
		return nil, err
	}
	// No notification is parsed for this property, keep the cached group in sync
	group, err := cli.Storage.Groups.GetGroup(jid)
	if err == nil && group != nil {
		group.MemberShareHistoryMode = mode
		_ = cli.Storage.Groups.UpsertOneGroup(group)
	}
	return &__.Empty{}, nil
}

func (s *Server) GetGroupMemberLabels(ctx context.Context, req *__.JidRequest) (*__.JsonList, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}
	jid, err := types.ParseJID(req.GetJid())
	if err != nil {
		return nil, err
	}
	labels, err := cli.Storage.GroupMemberLabels.GetGroupMemberLabels(jid)
	if err != nil {
		return nil, err
	}
	return toJsonList(labels)
}

func (s *Server) GetGroupMemberLabel(ctx context.Context, req *__.GroupMemberRequest) (*__.Json, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}
	jid, err := types.ParseJID(req.GetJid())
	if err != nil {
		return nil, err
	}
	member, err := types.ParseJID(req.GetMember())
	if err != nil {
		return nil, err
	}
	label, err := cli.Storage.GroupMemberLabels.GetGroupMemberLabel(jid, member.ToNonAD())
	if err != nil {
		return nil, err
	}
	return toJson(label)
}

func (s *Server) SetGroupMemberLabel(ctx context.Context, req *__.JidStringRequest) (*__.Empty, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}
	jid, err := types.ParseJID(req.GetJid())
	if err != nil {
		return nil, err
	}
	err = cli.SetGroupMemberLabel(ctx, jid, req.GetValue())
	if err != nil {
		return nil, err
	}
	return &__.Empty{}, nil
}

func (s *Server) UpdateGroupParticipants(ctx context.Context, req *__.UpdateParticipantsRequest) (*__.JsonList, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}
	jid, err := types.ParseJID(req.GetJid())
	if err != nil {
		return nil, err
	}
	participants := make([]types.JID, 0, len(req.GetParticipants()))
	for ind, p := range req.GetParticipants() {
		jid, err := types.ParseJID(p)
		if err != nil {
			return nil, fmt.Errorf("failed to parse JID at index %d (%s): %w", ind, p, err)
		}
		participants = append(participants, jid)
	}

	var action whatsmeow.ParticipantChange
	switch req.Action {
	case __.ParticipantAction_ADD:
		action = whatsmeow.ParticipantChangeAdd
	case __.ParticipantAction_REMOVE:
		action = whatsmeow.ParticipantChangeRemove
	case __.ParticipantAction_PROMOTE:
		action = whatsmeow.ParticipantChangePromote
	case __.ParticipantAction_DEMOTE:
		action = whatsmeow.ParticipantChangeDemote
	default:
		return nil, fmt.Errorf("unknown action: %v", req.Action)
	}
	result, err := cli.UpdateGroupParticipants(ctx, jid, participants, action)
	if err != nil {
		return nil, err
	}
	return toJsonList(result)
}

func (s *Server) SetGroupJoinApprovalMode(ctx context.Context, req *__.JidBoolRequest) (*__.Empty, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}
	jid, err := types.ParseJID(req.GetJid())
	if err != nil {
		return nil, err
	}
	err = cli.SetGroupJoinApprovalMode(ctx, jid, req.GetValue())
	if err != nil {
		return nil, err
	}
	return &__.Empty{}, nil
}

func (s *Server) GetGroupRequestParticipants(ctx context.Context, req *__.JidRequest) (*__.JsonList, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}
	jid, err := types.ParseJID(req.GetJid())
	if err != nil {
		return nil, err
	}
	result, err := cli.GetGroupRequestParticipants(ctx, jid)
	if err != nil {
		return nil, err
	}
	return toJsonList(result)
}

func (s *Server) LinkGroup(ctx context.Context, req *__.GroupLinkRequest) (*__.Empty, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}
	parent, err := types.ParseJID(req.GetJid())
	if err != nil {
		return nil, err
	}
	child, err := types.ParseJID(req.GetGroupId())
	if err != nil {
		return nil, err
	}
	err = cli.LinkGroup(ctx, parent, child)
	if err != nil {
		return nil, err
	}
	return &__.Empty{}, nil
}

func (s *Server) UnlinkGroup(ctx context.Context, req *__.GroupLinkRequest) (*__.Empty, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}
	parent, err := types.ParseJID(req.GetJid())
	if err != nil {
		return nil, err
	}
	child, err := types.ParseJID(req.GetGroupId())
	if err != nil {
		return nil, err
	}
	err = cli.UnlinkGroup(ctx, parent, child)
	if err != nil {
		return nil, err
	}
	return &__.Empty{}, nil
}

func (s *Server) GetSubGroups(ctx context.Context, req *__.JidRequest) (*__.JsonList, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}
	jid, err := types.ParseJID(req.GetJid())
	if err != nil {
		return nil, err
	}
	subGroups, err := cli.GetSubGroups(ctx, jid)
	if err != nil {
		return nil, err
	}
	return toJsonList(subGroups)
}

func (s *Server) GetLinkedGroupsParticipants(ctx context.Context, req *__.JidRequest) (*__.JsonList, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}
	jid, err := types.ParseJID(req.GetJid())
	if err != nil {
		return nil, err
	}
	participants, err := cli.GetLinkedGroupsParticipants(ctx, jid)
	if err != nil {
		return nil, err
	}
	return toJsonList(participants)
}

func (s *Server) UpdateGroupRequestParticipants(ctx context.Context, req *__.UpdateRequestParticipantsRequest) (*__.JsonList, error) {
	cli, err := s.Sm.Get(req.GetSession().GetId())
	if err != nil {
		return nil, err
	}
	jid, err := types.ParseJID(req.GetJid())
	if err != nil {
		return nil, err
	}
	participants := make([]types.JID, 0, len(req.GetParticipants()))
	for ind, p := range req.GetParticipants() {
		jid, err := types.ParseJID(p)
		if err != nil {
			return nil, fmt.Errorf("failed to parse JID at index %d (%s): %w", ind, p, err)
		}
		participants = append(participants, jid)
	}

	var action whatsmeow.ParticipantRequestChange
	switch req.Action {
	case __.ParticipantRequestAction_APPROVE:
		action = whatsmeow.ParticipantChangeApprove
	case __.ParticipantRequestAction_REJECT:
		action = whatsmeow.ParticipantChangeReject
	default:
		return nil, fmt.Errorf("unknown action: %v", req.Action)
	}
	result, err := cli.UpdateGroupRequestParticipants(ctx, jid, participants, action)
	if err != nil {
		return nil, err
	}
	return toJsonList(result)
}
