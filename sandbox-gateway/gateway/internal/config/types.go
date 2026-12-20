package config

// Config describes one gateway deployment. Exactly one backend section is
// present, matching Driver. Backend-specific defaults never cross that boundary.
type Config struct {
	Server     ServerConfig      `yaml:"server"`
	Driver     string            `yaml:"driver"`
	Database   DBConfig          `yaml:"database"`
	Docker     *DockerConfig     `yaml:"docker,omitempty"`
	Kubernetes *KubernetesConfig `yaml:"kubernetes,omitempty"`
	E2B        *E2BConfig        `yaml:"e2b,omitempty"`
	Auth       AuthConfig        `yaml:"auth"`
	OrphanGC   OrphanGCConfig    `yaml:"orphanGC"`
}

type ServerConfig struct {
	FinalizeTimeoutSeconds int `yaml:"finalizeTimeoutSeconds"`
}

type OrphanGCConfig struct {
	Enabled         bool `yaml:"enabled"`
	IntervalSeconds int  `yaml:"intervalSeconds"`
	MinAgeSeconds   int  `yaml:"minAgeSeconds"`
}

type AuthConfig struct {
	APIKeys []string `yaml:"apiKeys"`
}

// ProfileConfig is the environment advertised by the gateway discovery API.
type ProfileConfig struct {
	Image string `yaml:"image" json:"image"`
}

type DBConfig struct {
	// Driver is sqlite (default), mysql, or postgres.
	Driver string `yaml:"driver"`
	// Path is the SQLite file path (driver=sqlite).
	Path string `yaml:"path"`
	// DSN is required for PostgreSQL and mutually exclusive with MySQL fields.
	DSN string `yaml:"dsn"`
	// MySQL connection settings used when DSN is empty.
	Host     string `yaml:"host"`
	Port     int    `yaml:"port"`
	User     string `yaml:"user"`
	Password string `yaml:"password"`
	Name     string `yaml:"name"`   // database name
	Params   string `yaml:"params"` // DSN query string; default charset=utf8mb4&parseTime=True&loc=Local
}

// ResourceValues are CPU cores, memory MiB and workspace GiB.
type ResourceValues struct {
	CPUCores float64 `yaml:"cpuCores"`
	MemoryMB int64   `yaml:"memoryMB"`
	DiskGi   int64   `yaml:"diskGi"`
}

type ResourceConfig struct {
	Default ResourceValues `yaml:"default"`
	Max     ResourceValues `yaml:"max"`
}

type DockerConfig struct {
	Image     string                   `yaml:"image"`
	Profiles  map[string]ProfileConfig `yaml:"profiles,omitempty"`
	Network   string                   `yaml:"network"`
	ShmSize   string                   `yaml:"shmSize"`
	Resources ResourceConfig           `yaml:"resources"`
}

type KubernetesConfig struct {
	Image           string                   `yaml:"image"`
	Profiles        map[string]ProfileConfig `yaml:"profiles,omitempty"`
	InCluster       bool                     `yaml:"inCluster"`
	Kubeconfig      string                   `yaml:"kubeconfig"`
	Namespace       string                   `yaml:"namespace"`
	StorageClass    string                   `yaml:"storageClass"`
	PVCAnnotations  map[string]string        `yaml:"pvcAnnotations,omitempty"`
	ImagePullSecret string                   `yaml:"imagePullSecret"`
	ImagePullPolicy string                   `yaml:"imagePullPolicy"`
	Resources       ResourceConfig           `yaml:"resources"`
	// Zero fixed requests select ratio-based scheduling requests.
	CPURequestCores    float64 `yaml:"cpuRequestCores"`
	MemoryRequestMB    int64   `yaml:"memoryRequestMB"`
	CPURequestRatio    float64 `yaml:"cpuRequestRatio"`
	MemoryRequestRatio float64 `yaml:"memoryRequestRatio"`
}

// E2BDialectTencentAGS selects Tencent Cloud Agent Sandbox (AGS).
const E2BDialectTencentAGS = "tencent-ags"

// E2BConfig has explicit provider addresses and named prepared templates.
// One template is selected automatically; multiple templates require a default.
type E2BConfig struct {
	// Dialect names an E2B-compatible provider with documented protocol
	// differences; empty means standard E2B / Embed behavior.
	Dialect              string                       `yaml:"dialect,omitempty"`
	APIURL               string                       `yaml:"apiURL"`
	SandboxURL           string                       `yaml:"sandboxURL"`
	APIKey               string                       `yaml:"apiKey" json:"-"`
	StateDir             string                       `yaml:"stateDir"`
	BootTimeoutSeconds   int                          `yaml:"bootTimeoutSeconds"`
	LeaseSeconds         int                          `yaml:"leaseSeconds"`
	RenewIntervalSeconds int                          `yaml:"renewIntervalSeconds"`
	AutoPause            bool                         `yaml:"autoPause"`
	DefaultTemplate      string                       `yaml:"defaultTemplate,omitempty"`
	Templates            map[string]E2BTemplateConfig `yaml:"templates"`
}

type E2BTemplateConfig struct {
	TemplateID string  `yaml:"templateID"`
	CPUCores   float64 `yaml:"cpuCores"`
	MemoryMB   int64   `yaml:"memoryMB"`
	// Minimum initially available workspace; not a resizable disk quota.
	DiskGi int64 `yaml:"diskGi"`
}
