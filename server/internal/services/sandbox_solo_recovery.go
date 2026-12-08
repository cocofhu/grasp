package services

import "context"

func (s *SandboxService) EnsureSoloRunning(ctx context.Context, id uint) error {
	return s.soloResident.recovery.EnsureSoloRunning(ctx, id)
}

func (s *SandboxService) RecoverSoloSandboxes(ctx context.Context) {
	s.soloResident.recovery.RecoverSoloSandboxes(ctx)
}

func (s *SandboxService) RunSoloRecovery(ctx context.Context) {
	s.soloResident.recovery.RunSoloRecovery(ctx)
}

func (s *SandboxService) ReleaseVanishedSoloSandboxes(ctx context.Context) {
	s.soloResident.recovery.ReleaseVanishedSoloSandboxes(ctx)
}

func (s *SandboxService) ResumeSolo(ctx context.Context, id uint) (bool, error) {
	return s.soloResident.recovery.ResumeSolo(ctx, id)
}
