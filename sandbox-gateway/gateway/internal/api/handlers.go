package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"sandbox-gateway/internal/config"
	"sandbox-gateway/internal/driver"
	"sandbox-gateway/internal/models"
	"sandbox-gateway/internal/service"
	"sandbox-gateway/internal/store"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"

	"github.com/cocofhu/grasp/link"
)

// Handler holds dependencies for the control-plane HTTP handlers.
type Handler struct {
	svc            *service.SandboxService
	profiles       map[string]config.ProfileConfig
	inventorySlots chan struct{}
}

// NewHandler builds a Handler.
func NewHandler(svc *service.SandboxService) *Handler {
	// Share the foreground provider budget across concurrent inventories.
	return &Handler{svc: svc, inventorySlots: make(chan struct{}, 4)}
}

// createSandboxBody is the POST /sandboxes body.
type createSandboxBody struct {
	Bootstrap *link.Bootstrap `json:"bootstrap"`
	Profile   string          `json:"profile"`
	Image     string          `json:"image"`
	// Provider selects the agent CLI (e.g. "cursor", "claude_code", "opencode").
	// The published image is one universal-sandbox; the gateway injects
	// AGENT_PROVIDER. Ignored when Image is set explicitly.
	Provider     string            `json:"provider"`
	Env          map[string]string `json:"env"`
	Labels       map[string]string `json:"labels"`
	WorkspaceDir string            `json:"workspaceDir"`
	Mounts       []string          `json:"mounts"`
	Config       *configInject     `json:"config"`
	Resources    *resourceRequest  `json:"resources"`
}

// resourceRequest is the optional per-sandbox resource limit block.
// Zero / omitted fields use gateway defaults (see kubernetes.* in config).
type resourceRequest struct {
	CPUCores float64 `json:"cpuCores"`
	MemoryMB int64   `json:"memoryMB"`
	DiskGi   int64   `json:"diskGi"`
}

type configInject struct {
	ConfigRoot string `json:"configRoot"`
	HostPath   string `json:"hostPath"`
}

// sandboxDTO is the API representation of a sandbox.
type sandboxDTO struct {
	WorkspaceRevision string            `json:"workspaceRevision,omitempty"`
	WorkloadReleased  bool              `json:"workloadReleased"`
	RunnerOnline      bool              `json:"runnerOnline"`
	RuntimeBinding    string            `json:"runtimeBinding,omitempty"`
	ID                string            `json:"id"`
	Name              string            `json:"name"`
	Status            string            `json:"status"`
	Image             string            `json:"image"`
	Namespace         string            `json:"namespace,omitempty"`
	Error             string            `json:"error,omitempty"`
	Labels            map[string]string `json:"labels,omitempty"`
	Resources         *resourceDTO      `json:"resources,omitempty"`
	EnvKeys           []string          `json:"envKeys"`
	WorkspaceDir      string            `json:"workspaceDir"`
}

type resourceDTO struct {
	CPUCores float64 `json:"cpuCores"`
	MemoryMB int64   `json:"memoryMB"`
	DiskGi   int64   `json:"diskGi"`
}

// toDTO renders a Sandbox with an allocation binding.
func toDTO(sb *models.Sandbox, online func(*models.Sandbox, string) bool) (sandboxDTO, error) {
	metadata, err := service.SavedMetadata(sb)
	if err != nil {
		return sandboxDTO{}, err
	}
	dto := sandboxDTO{
		WorkloadReleased: sb.WorkloadReleased,
		RuntimeBinding:   metadata.RuntimeBinding,

		ID:           sb.ID,
		Name:         sb.Name,
		Status:       sb.Status,
		Image:        sb.Image,
		Namespace:    sb.Namespace,
		Error:        sb.Error,
		Labels:       metadata.Labels,
		EnvKeys:      metadata.EnvKeys,
		WorkspaceDir: metadata.WorkspaceDir,
	}
	if sb.Status == models.StatusRunning && !sb.WorkloadReleased {
		if metadata.RestoreRevision == "" {
			dto.RunnerOnline = online(sb, metadata.RuntimeBinding)
		} else if online(sb, metadata.RestoreRevision) {
			dto.WorkspaceRevision = metadata.RestoreRevision
		}
	}
	if sb.CPUCores > 0 || sb.MemoryMB > 0 || sb.DiskGi > 0 {
		dto.Resources = &resourceDTO{
			CPUCores: sb.CPUCores,
			MemoryMB: sb.MemoryMB,
			DiskGi:   sb.DiskGi,
		}
	}
	return dto, nil
}

func (h *Handler) writeSandbox(c *gin.Context, status int, sb *models.Sandbox) {
	dto, err := toDTO(sb, func(row *models.Sandbox, token string) bool {
		return h.svc.RunnerOnline(c.Request.Context(), row.ID, token)
	})
	if err != nil {
		h.notFoundOr500(c, err)
		return
	}
	c.JSON(status, dto)
}

// serviceRequest flattens the resource limits after profile resolution.
func (body createSandboxBody) serviceRequest() service.CreateRequest {
	var cfg *driver.ConfigInject
	if body.Config != nil {
		cfg = &driver.ConfigInject{
			ConfigRoot: body.Config.ConfigRoot,
			HostPath:   body.Config.HostPath,
		}
	}
	create := service.CreateRequest{
		Bootstrap:    body.Bootstrap,
		Image:        body.Image,
		Provider:     body.Provider,
		Env:          body.Env,
		Labels:       body.Labels,
		WorkspaceDir: body.WorkspaceDir,
		Mounts:       body.Mounts,
		Config:       cfg,
	}
	if body.Resources != nil {
		create.CPUCores = body.Resources.CPUCores
		create.MemoryMB = body.Resources.MemoryMB
		create.DiskGi = body.Resources.DiskGi
	}
	return create
}

// Create handles POST /sandboxes.
func (h *Handler) Create(c *gin.Context) {
	var body createSandboxBody
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil || decoder.Decode(new(any)) != io.EOF {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid create options"})
		return
	}
	if reservedInputs(body.Env) || (body.Config != nil && body.Config.HostPath == "") {
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}
	if body.Profile != "" {
		profile, ok := h.profiles[body.Profile]
		if !ok || strings.TrimSpace(profile.Image) == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "unknown sandbox environment profile"})
			return
		}
		if body.Image != "" && body.Image != profile.Image {
			c.JSON(http.StatusBadRequest, gin.H{"error": "image conflicts with sandbox environment profile"})
			return
		}
		body.Image = profile.Image
	}
	record, err := h.svc.Create(c.Request.Context(), body.serviceRequest())
	if err != nil {
		// Input validation errors are client faults.
		status := http.StatusInternalServerError
		if errors.Is(err, store.ErrClosedReservation) || errors.Is(err, store.ErrDuplicateReservation) {
			status = http.StatusConflict
		} else if errors.Is(err, store.ErrInvalidLabel) || errors.Is(err, service.ErrWorkspaceDir) || errors.Is(err, service.ErrBootstrapRequired) || errors.Is(err, service.ErrRestoreInputs) || isClientResourceError(err) {
			status = http.StatusBadRequest
			log.Ctx(c.Request.Context()).Warn().Str("error_type", fmt.Sprintf("%T", err)).Msg("create sandbox rejected")
		} else {
			log.Ctx(c.Request.Context()).Error().Str("error_type", fmt.Sprintf("%T", err)).Msg("create sandbox failed")
		}
		c.JSON(status, gin.H{"error": err.Error()})
		return
	}
	log.Ctx(c.Request.Context()).Info().Msg("sandbox create accepted")
	h.writeSandbox(c, http.StatusAccepted, record)
}

func isClientResourceError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "cpuCores") ||
		strings.Contains(msg, "memoryMB") ||
		strings.Contains(msg, "diskGi") ||
		strings.Contains(msg, "E2B template") ||
		strings.Contains(msg, "E2B resources")
}

// CloseReservation acknowledges absence only after excluding late creation.
func (h *Handler) CloseReservation(c *gin.Context) {
	var body struct {
		Installation string `json:"installation" binding:"required"`
		Name         string `json:"name" binding:"required"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	closed, err := h.svc.CloseReservation(c.Request.Context(), body.Installation, body.Name)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, store.ErrInvalidLabel) {
			status = http.StatusBadRequest
		}
		c.JSON(status, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"closed": closed})
}

// List handles GET /sandboxes.
// Optional repeated query param: label=key:value (AND). Value may contain ':'.
func (h *Handler) List(c *gin.Context) {
	labels, err := parseLabelQuery(c.QueryArray("label"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	items, err := h.svc.List(service.ListFilter{Labels: labels})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	online := h.svc.InventoryObserver(ctx)
	out := make([]sandboxDTO, len(items))
	errs := make([]error, len(items))
	var group sync.WaitGroup
	for i := range items {
		select {
		case h.inventorySlots <- struct{}{}:
		case <-ctx.Done():
			group.Wait()
			c.AbortWithStatus(http.StatusServiceUnavailable)
			return
		}
		group.Go(func() {
			defer func() { <-h.inventorySlots }()
			out[i], errs[i] = toDTO(&items[i], online)
		})
	}
	group.Wait()
	if ctx.Err() != nil {
		c.AbortWithStatus(http.StatusServiceUnavailable)
		return
	}
	for _, err := range errs {
		if err != nil {
			h.notFoundOr500(c, err)
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{"sandboxes": out})
}

// parseLabelQuery parses repeated "key:value" label filters.
func parseLabelQuery(raw []string) (map[string]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	out := make(map[string]string, len(raw))
	for _, item := range raw {
		key, value, ok := strings.Cut(item, ":")
		if !ok || key == "" {
			return nil, fmt.Errorf("invalid label filter %q, want key:value", item)
		}
		out[key] = value
	}
	return out, nil
}

// Get handles GET /sandboxes/:id.
func (h *Handler) Get(c *gin.Context) {
	sb, err := h.svc.Poll(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.notFoundOr500(c, err)
		return
	}
	h.writeSandbox(c, http.StatusOK, sb)
}

// Only the Gateway may synthesize the guest download location and ticket.
func reservedInputs(env map[string]string) bool {
	for _, k := range []string{"GRASP_RUNTIME_URL", "SANDBOX_INJECT", "SANDBOX_INJECT_HEADERS", "GRASP_BOOT_ALLOCATION"} {
		if _, ok := env[k]; ok {
			return true
		}
	}
	return false
}

// Start handles POST /sandboxes/:id/start.
func (h *Handler) Start(c *gin.Context) {
	var opts driver.StartOptions
	if c.Request.ContentLength != 0 {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 256<<10)
		decoder := json.NewDecoder(c.Request.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&opts); err != nil || decoder.Decode(new(any)) != io.EOF {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid start options"})
			return
		}
	}
	if reservedInputs(opts.RestoreEnv) {
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}
	if err := h.svc.StartPrepared(c.Request.Context(), c.Param("id"), opts); err != nil {
		h.notFoundOr500(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "starting"})
}

// WorkspaceRestore exchanges a revision for a private writer, or commits it.
func (h *Handler) WorkspaceRestore(c *gin.Context) {
	var req struct {
		RuntimeBinding string `json:"runtimeBinding"`
		WorkspaceDir   string `json:"workspaceDir"`
		Revision       string `json:"revision"`
		Writer         string `json:"writer"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8192)
	if c.ShouldBindJSON(&req) != nil || (req.Writer == "") == (req.Revision == "") {
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}
	writer, err := h.svc.WorkspaceRestore(c.Request.Context(), c.Param("id"), req.RuntimeBinding, req.WorkspaceDir, req.Revision, req.Writer)
	if err != nil {
		c.AbortWithStatus(http.StatusConflict)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"writer": writer})
}

// PrepareFileStop returns an offer without changing workload state.
func (h *Handler) PrepareFileStop(c *gin.Context) {
	ticket, seal, err := h.svc.PrepareFileStop(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.notFoundOr500(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ticket": ticket, "seal": seal})
}

// ConfirmFileStop releases only the workload observed during preparation.
func (h *Handler) ConfirmFileStop(c *gin.Context) {
	var opts struct {
		Ticket     string `json:"ticket"`
		BackupKeep int    `json:"backupKeep"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
	if err := c.ShouldBindJSON(&opts); err != nil || opts.BackupKeep < 1 || opts.Ticket == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid file release"})
		return
	}
	if err := h.svc.ConfirmFileStop(c.Request.Context(), c.Param("id"), opts.BackupKeep, opts.Ticket); err != nil {
		h.notFoundOr500(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "stopped"})
}

// Stop handles POST /sandboxes/:id/stop.
func (h *Handler) Stop(c *gin.Context) {
	opts := driver.StopOptions{BackupKeep: 1}
	if c.Request.ContentLength != 0 {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
		if err := c.ShouldBindJSON(&opts); err != nil || opts.BackupKeep < 1 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid stop options"})
			return
		}
	}
	if err := h.svc.Stop(c.Request.Context(), c.Param("id"), opts.BackupKeep); err != nil {
		h.notFoundOr500(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "stopped"})
}

// Destroy handles DELETE /sandboxes/:id.
func (h *Handler) Destroy(c *gin.Context) {
	if err := h.svc.Destroy(c.Request.Context(), c.Param("id")); err != nil {
		h.notFoundOr500(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "destroyed"})
}

// Read exactly one explicit decision. Decoding into a bool field would
// accept missing, null or duplicate keys and could silently discard a volume.
func readPreserveData(body io.Reader) (bool, bool) {
	d := json.NewDecoder(body)
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return false, false
	}
	if key, err := d.Token(); err != nil || key != "preserveData" {
		return false, false
	}
	value, err := d.Token()
	preserve, ok := value.(bool)
	if err != nil || !ok {
		return false, false
	}
	if tok, err := d.Token(); err != nil || tok != json.Delim('}') {
		return false, false
	}
	_, err = d.Token()
	return preserve, errors.Is(err, io.EOF)
}

// Reinstall handles POST /sandboxes/:id/reinstall.
func (h *Handler) Reinstall(c *gin.Context) {
	preserve, ok := readPreserveData(http.MaxBytesReader(c.Writer, c.Request.Body, 1024))
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "expected a single preserveData boolean"})
		return
	}

	if err := h.svc.Reinstall(c.Request.Context(), c.Param("id"), preserve); err != nil {
		if errors.Is(err, service.ErrReinstallRejected) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		h.notFoundOr500(c, err)
		return
	}
	log.Ctx(c.Request.Context()).Info().Bool("preserve_data", preserve).Msg("sandbox reinstall accepted")
	msg := "sandbox reinstall started"
	if preserve {
		msg = "sandbox reinstall started (data volumes preserved)"
	}
	c.JSON(http.StatusAccepted, gin.H{
		"id":           c.Param("id"),
		"status":       "reinstalling",
		"preserveData": preserve,
		"message":      msg,
	})
}

// Status handles GET /sandboxes/:id/status.
func (h *Handler) Status(c *gin.Context) {
	st, err := h.svc.Status(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.notFoundOr500(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": string(st)})
}

func (h *Handler) Logs(c *gin.Context) {
	tail := 5000
	if raw := strings.TrimSpace(c.Query("tail")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid tail"})
			return
		}
		if n > 0 {
			tail = n
		}
	}
	content, err := h.svc.Logs(c.Request.Context(), c.Param("id"), tail)
	if err != nil {
		if errors.Is(err, service.ErrLogsUnsupported) {
			c.JSON(http.StatusNotImplemented, gin.H{"error": err.Error()})
			return
		}
		h.notFoundOr500(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"content": content})
}

// LastExit handles GET /sandboxes/:id/exit: {"exit": ExitInfo|null}.
func (h *Handler) LastExit(c *gin.Context) {
	e, err := h.svc.LastExit(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.notFoundOr500(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"exit": e})
}

func (h *Handler) notFoundOr500(c *gin.Context, err error) {
	if errors.Is(err, service.ErrRestoreInputs) {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if errors.Is(err, service.ErrRestorePending) {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error(), "error_code": "restore_pending"})
		return
	}
	if errors.Is(err, service.ErrDeleteAwaitingCreate) {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error(), "error_code": "delete_pending"})
		return
	}
	if errors.Is(err, driver.ErrPausePending) {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": driver.ErrPausePending.Error(), "error_code": driver.PausePendingCode})
		return
	}
	if errors.Is(err, store.ErrNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "sandbox not found"})
		return
	}
	log.Ctx(c.Request.Context()).Error().
		Str("error_type", fmt.Sprintf("%T", err)).
		Str("method", c.Request.Method).
		Str("path", c.FullPath()).
		Msg("request handler failed")
	c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
}
