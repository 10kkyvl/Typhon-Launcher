package lan

import (
	"log/slog"
	"time"
)

func (s *Service) announceLoop(run *runState) {
	defer run.wg.Done()
	s.sendAnnounces(run)
	ticker := time.NewTicker(announceInterval)
	defer ticker.Stop()
	for {
		select {
		case <-run.ctx.Done():
			return
		case <-ticker.C:
			s.sendAnnounces(run)
		case <-run.changed:
			s.sendAnnounces(run)
		}
	}
}

func (s *Service) sendAnnounces(run *runState) {
	run.mu.Lock()
	ids := make([]string, 0, len(run.seeded))
	for id := range run.seeded {
		ids = append(ids, id)
	}
	run.mu.Unlock()
	if len(ids) == 0 {
		return
	}

	shares := s.Shares()
	byID := make(map[string]Share, len(shares))
	for _, sh := range shares {
		byID[sh.GameID] = sh
	}
	port := run.cl.localPort()
	now := time.Now()

	for _, id := range ids {
		sh, ok := byID[id]
		if !ok || !sh.Enabled {
			continue
		}
		payload, err := encodeAnnounce(announceMsg{
			V:        1,
			ID:       s.selfID,
			Host:     s.hostname,
			Port:     port,
			GameID:   sh.GameID,
			Title:    sh.Title,
			Version:  sh.Version,
			Exe:      sh.Exe,
			Size:     sh.SizeBytes,
			InfoHash: sh.InfoHash,
			TS:       now.Unix(),
		})
		if err != nil {
			slog.Error("encode lan announce", "gameId", id, "error", err)
			continue
		}
		if err := run.transport.Send(run.ctx, payload); err != nil {
			if run.ctx.Err() != nil {
				return
			}
			slog.Warn("send lan announce", "error", err)
			continue
		}
		run.stats.addSent(1)
	}
	s.emit("lan:stats", s.StatsOf())
}

func (s *Service) receiveLoop(run *runState) {
	defer run.wg.Done()
	for {
		payload, addr, err := run.transport.Recv(run.ctx)
		if err != nil {
			if run.ctx.Err() != nil {
				return
			}
			slog.Warn("receive lan announce", "error", err)
			continue
		}
		now := time.Now()
		run.limiter.prune(now)
		if !run.limiter.allow(addr, now) {
			run.stats.reject("rate_limited")
			s.emit("lan:stats", s.StatsOf())
			continue
		}
		msg, err := decodeAnnounce(payload, addr, s.selfID, now)
		if err != nil {
			run.stats.reject(reasonFor(err))
			s.emit("lan:stats", s.StatsOf())
			continue
		}
		run.stats.addReceived()
		if !run.table.observe(msg, addr, now) {
			run.stats.reject("capacity")
			s.emit("lan:stats", s.StatsOf())
			continue
		}
		s.emit("lan:peers", run.table.list(now))
		s.emit("lan:stats", s.StatsOf())
	}
}
