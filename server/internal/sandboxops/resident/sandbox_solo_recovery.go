package resident

import "context"

func (s *Service) EnsureSoloRunning(ctx context.Context, id uint) error {
	return s.soloResident.recovery.EnsureSoloRunning(ctx, id)
}

func (s *Service) RecoverSoloSandboxes(ctx context.Context) {
	s.soloResident.recovery.RecoverSoloSandboxes(ctx)
}

func (s *Service) RunSoloRecovery(ctx context.Context, retryQueues func()) {
	s.soloResident.recovery.RunSoloRecovery(ctx, retryQueues)
}

func (s *Service) ReleaseVanishedSoloSandboxes(ctx context.Context) {
	s.soloResident.recovery.ReleaseVanishedSoloSandboxes(ctx)
}

func (s *Service) ResumeSolo(ctx context.Context, id uint) (bool, error) {
	return s.soloResident.recovery.ResumeSolo(ctx, id)
}
