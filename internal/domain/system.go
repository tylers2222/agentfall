// Package domain holds the core types and business logic.
// It has no knowledge of HTTP, storage, or the frontend.
package domain

import "time"

// SystemInfo describes the running binary.
type SystemInfo struct {
	Version   string    `json:"version"`
	StartedAt time.Time `json:"startedAt"`
	Uptime    string    `json:"uptime"`
}

// SystemService reports information about the running process.
type SystemService struct {
	version   string
	startedAt time.Time
}

func NewSystemService(version string) *SystemService {
	return &SystemService{version: version, startedAt: time.Now()}
}

func (s *SystemService) Info() SystemInfo {
	return SystemInfo{
		Version:   s.version,
		StartedAt: s.startedAt,
		Uptime:    time.Since(s.startedAt).Round(time.Second).String(),
	}
}
