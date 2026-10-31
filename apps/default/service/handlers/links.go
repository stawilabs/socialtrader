package handlers

import (
	"context"

	"buf.build/gen/go/stawi/socialtrader/connectrpc/go/v2/socialtrader/v1/socialtraderv1connect"
	socialtraderv1 "buf.build/gen/go/stawi/socialtrader/protocolbuffers/go/socialtrader/v1"
	"connectrpc.com/connect/v2"
	"github.com/pitabwire/frame/v3/security"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/stawilabs/socialtrader/apps/default/service/business"
)

// LinksServer serves LinkService.
type LinksServer struct {
	links *business.LinkService

	socialtraderv1connect.UnimplementedLinkServiceHandler
}

// NewLinksServer creates the LinkService handler.
func NewLinksServer(links *business.LinkService) *LinksServer {
	return &LinksServer{links: links}
}

// profileID returns the caller's profile or an Unauthenticated error.
func profileID(ctx context.Context) (string, error) {
	id := security.ClaimsFromContext(ctx).GetProfileID()
	if id == "" {
		return "", connect.NewError(connect.CodeUnauthenticated, "a signed-in profile is required")
	}
	return id, nil
}

// IssueNonce returns the SIWE message the wallet signs.
func (s *LinksServer) IssueNonce(
	ctx context.Context, req *socialtraderv1.IssueNonceRequest,
) (*socialtraderv1.IssueNonceResponse, error) {
	pid, err := profileID(ctx)
	if err != nil {
		return nil, err
	}
	nonce, err := s.links.IssueNonce(ctx, pid, req.GetWallet())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &socialtraderv1.IssueNonceResponse{
		Nonce: nonce.Nonce, ExpiresAt: timestamppb.New(nonce.ExpiresAt), Message: nonce.Message,
	}, nil
}

// LinkWallet verifies the signature and binds the wallet.
func (s *LinksServer) LinkWallet(
	ctx context.Context, req *socialtraderv1.LinkWalletRequest,
) (*socialtraderv1.LinkWalletResponse, error) {
	pid, err := profileID(ctx)
	if err != nil {
		return nil, err
	}
	link, err := s.links.LinkWallet(ctx, pid, req.GetWallet(), req.GetSignature())
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &socialtraderv1.LinkWalletResponse{
		ProfileId: link.ProfileID, Wallet: link.Wallet, LinkedAt: timestamppb.New(link.LinkedAt),
	}, nil
}

// GetLinkedWallet returns the caller's linked wallet.
func (s *LinksServer) GetLinkedWallet(
	ctx context.Context, _ *socialtraderv1.GetLinkedWalletRequest,
) (*socialtraderv1.GetLinkedWalletResponse, error) {
	pid, err := profileID(ctx)
	if err != nil {
		return nil, err
	}
	link, err := s.links.LinkedWallet(ctx, pid)
	if err != nil {
		return nil, toConnectError(ctx, err)
	}
	return &socialtraderv1.GetLinkedWalletResponse{Wallet: link.Wallet, LinkedAt: timestamppb.New(link.LinkedAt)}, nil
}
