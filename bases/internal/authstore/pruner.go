package authstore

import (
	"context"
	"log"
	"time"
)

// Pruner periodically deletes expired rows from all OIDC tables.
type Pruner struct {
	codes    *CodeManager
	access   *AccessTokenManager
	refresh  *RefreshTokenManager
	pkce     *PKCEManager
	interval time.Duration
}

// NewPruner creates a Pruner that runs every interval.
func NewPruner(codes *CodeManager, access *AccessTokenManager, refresh *RefreshTokenManager, pkce *PKCEManager, interval time.Duration) *Pruner {
	return &Pruner{
		codes:    codes,
		access:   access,
		refresh:  refresh,
		pkce:     pkce,
		interval: interval,
	}
}

// Run starts the pruner loop. It blocks until ctx is cancelled.
func (p *Pruner) Run(ctx context.Context) {
	ticker := time.NewTicker(p.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			p.prune(ctx)
		}
	}
}

func (p *Pruner) prune(ctx context.Context) {
	if err := p.codes.PruneExpired(ctx); err != nil {
		log.Printf("authstore pruner: pruning auth codes: %v", err)
	}
	if err := p.access.PruneExpired(ctx); err != nil {
		log.Printf("authstore pruner: pruning access tokens: %v", err)
	}
	if err := p.refresh.PruneExpired(ctx); err != nil {
		log.Printf("authstore pruner: pruning refresh tokens: %v", err)
	}
	if err := p.pkce.PruneExpired(ctx); err != nil {
		log.Printf("authstore pruner: pruning PKCE data: %v", err)
	}
}
