package domain

import "time"

type SystemInfo struct {
	Version   string    `json:"version"`
	StartedAt time.Time `json:"startedAt"`
	Uptime    string    `json:"uptime"`
}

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
