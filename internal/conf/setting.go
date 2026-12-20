package conf

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "time/tzdata"

	"github.com/pkg/errors"
	"gopkg.in/ini.v1"

	embedConf "zgia.net/book/conf"
	log "zgia.net/book/internal/logger"
	"zgia.net/book/internal/util"
)

// IsProdMode returns true if the application is running in production mode.
func IsProdMode() bool {
	return strings.EqualFold(App.RunMode, "prod")
}

// PageSize makes sure page size is in allowed range.
func PageSize(size int) int {
	if size <= 0 {
		size = API.ResponseItems
	} else if size > API.MaxResponseItems {
		size = API.MaxResponseItems
	}
	return size
}

func init() {
	// Initialize the primary logger until logging service is up.
	log.NewConsole()
}

// File is the configuration object.
var File *ini.File

// Init initializes configuration from conf assets and given custom configuration file.
// If `customConf` is empty, it falls back to default location, i.e. "<WORK DIR>/custom".
// It is safe to call this function multiple times with desired `customConf`, but it is
// not concurrent safe.
//
// NOTE: The order of loading configuration sections matters as one may depend on another.
//
// ⚠️ WARNING: Do not print anything in this function other than warnings.
func Init(customConf string) error {
	var err error

	data, err := embedConf.Files.ReadFile("app.ini")
	if err != nil {
		return errors.Wrap(err, `read default "app.ini"`)
	}

	File, err = ini.LoadSources(ini.LoadOptions{IgnoreInlineComment: true}, data)
	if err != nil {
		return errors.Wrap(err, "parse 'conf/app.ini'")
	}
	File.NameMapper = ini.SnackCase

	if customConf == "" {
		customConf = filepath.Join(util.CustomDir(), "conf", "app.ini")
	} else {
		customConf, err = filepath.Abs(customConf)
		if err != nil {
			return errors.Wrap(err, "get absolute path")
		}

		os.Setenv("BOOK_WORK_DIR", strings.Replace(customConf, "/custom/conf/app.ini", "", 1))
	}

	CustomConf = customConf

	if util.IsFile(customConf) {
		if err = File.Append(customConf); err != nil {
			return errors.Wrapf(err, "append %q", customConf)
		}
	} else {
		log.Warnf("Custom config %q is not exist.\n\n", customConf)
	}

	if err = File.Section(ini.DefaultSection).MapTo(&App); err != nil {
		return errors.Wrap(err, "mapping default section")
	}

	// ***************************
	// ----- Server settings -----
	// ***************************

	if err = File.Section("server").MapTo(&Server); err != nil {
		return errors.Wrap(err, "mapping [server] section")
	}

	if !strings.HasSuffix(Server.ExternalURL, "/") {
		Server.ExternalURL += "/"
	}
	Server.URL, err = url.Parse(Server.ExternalURL)
	if err != nil {
		return errors.Wrapf(err, "parse '[server] EXTERNAL_URL' %q", err)
	}

	// Subpath should start with '/' and end without '/', i.e. '/{subpath}'.
	Server.Subpath = strings.TrimRight(Server.URL.Path, "/")
	Server.SubpathDepth = strings.Count(Server.Subpath, "/")

	// *****************************
	// ----- Database settings -----
	// *****************************

	if err = File.Section("database").MapTo(&Database); err != nil {
		return errors.Wrap(err, "mapping [database] section")
	}

	// *************************
	// ----- Time settings -----
	// *************************

	if err = File.Section("time").MapTo(&Time); err != nil {
		return errors.Wrap(err, "mapping [time] section")
	}

	// Asia/Shanghai
	// time.Local 同时决定 xorm 读写数据库的时区（见 db.NewEngine），
	// 以及应用内 time.Now() 的默认时区。
	loc, err := time.LoadLocation(Time.Zone)
	if err != nil {
		log.Warnf("load time zone %q failed: %v, fallback to UTC+8", Time.Zone, err)
		loc = time.FixedZone("CST", 8*3600)
	}
	time.Local = loc

	Time.FormatLayout = map[string]string{
		"ANSIC":       time.ANSIC,
		"UnixDate":    time.UnixDate,
		"RubyDate":    time.RubyDate,
		"RFC822":      time.RFC822,
		"RFC822Z":     time.RFC822Z,
		"RFC850":      time.RFC850,
		"RFC1123":     time.RFC1123,
		"RFC1123Z":    time.RFC1123Z,
		"RFC3339":     time.RFC3339,
		"RFC3339Nano": time.RFC3339Nano,
		"Kitchen":     time.Kitchen,
		"Stamp":       time.Stamp,
		"StampMilli":  time.StampMilli,
		"StampMicro":  time.StampMicro,
		"StampNano":   time.StampNano,
	}[Time.Format]
	if Time.FormatLayout == "" {
		Time.FormatLayout = time.RFC3339
	}

	// *************************
	// ----- I18n settings -----
	// *************************

	I18n = new(i18nConf)
	if err = File.Section("i18n").MapTo(I18n); err != nil {
		return errors.Wrap(err, "mapping [i18n] section")
	}

	if err = File.Section("http").MapTo(&HTTP); err != nil {
		return errors.Wrap(err, "mapping [http] section")
	} else if err = File.Section("api").MapTo(&API); err != nil {
		return errors.Wrap(err, "mapping [api] section")
	} else if err = File.Section("covers").MapTo(&Covers); err != nil {
		return errors.Wrap(err, "mapping [covers] section")
	}
	if err = File.Section("illustrations").MapTo(&Illustrations); err != nil {
		return errors.Wrap(err, "mapping [illustrations] section")
	}

	OllamaModels = parseOllamaModels(File.Section("ollama").Key("MODELS").String())

	if Covers.MaxSize <= 0 {
		Covers.MaxSize = 5 * 1024
	}
	if Covers.MaxMemory <= 0 {
		Covers.MaxMemory = 32
	}

	if Illustrations.MaxOriginSize <= 0 {
		Illustrations.MaxOriginSize = 10 * 1024
	}
	if Illustrations.MaxBatch <= 0 {
		Illustrations.MaxBatch = 10
	}
	if Illustrations.MaxMemory <= 0 {
		Illustrations.MaxMemory = 110
	}
	if Illustrations.DisplayEdge <= 0 {
		Illustrations.DisplayEdge = 1600
	}
	if Illustrations.Quality <= 0 || Illustrations.Quality > 100 {
		Illustrations.Quality = 82
	}

	HasRobotsTxt = util.IsFile(filepath.Join(util.CustomDir(), "robots.txt"))
	return nil
}

var (
	logDir     string
	logDirOnce sync.Once
)

func parseOllamaModels(value string) []string {
	models := []string{}
	seen := make(map[string]bool)
	for _, item := range strings.Split(value, ",") {
		name := strings.TrimSpace(item)
		if name != "" && !seen[name] {
			models = append(models, name)
			seen[name] = true
		}
	}
	return models
}

// OllamaModel 兼容未传模型的已有客户端，只允许调用配置中的模型。
func OllamaModel(requested string) (string, bool) {
	for _, model := range OllamaModels {
		if requested == "" || model == requested {
			return model, true
		}
	}
	return "", false
}

func LogDir() string {
	logDirOnce.Do(func() {
		LogDir := File.Section("log").Key("ROOT_PATH").MustString(filepath.Join(util.WorkDir(), "log"))

		logDir = util.EnsureAbs(LogDir)
	})

	return logDir
}

// MustInit panics if configuration initialization failed.
func MustInit(customConf string) {
	err := Init(customConf)
	if err != nil {
		panic(err)
	}
}
