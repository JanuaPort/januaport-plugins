module github.com/januaport/januaport-plugins/desktop-runner

go 1.26.12

// Entwicklung bis zum Pin des veröffentlichten Laufkern-Commits (#2065).
replace github.com/januaport/januaport-plugins/laufkern => ../laufkern

require (
	github.com/januaport/januaport-plugins/laufkern v0.0.0
	github.com/go-ole/go-ole v1.3.0
	github.com/pjbgf/sha1cd v0.8.0
	github.com/robfig/cron/v3 v3.0.1
	github.com/wailsapp/go-webview2 v1.0.19
	golang.org/x/net v0.65.0
	golang.org/x/sys v0.51.0
	gopkg.in/yaml.v3 v3.0.1
)

require github.com/jchv/go-winloader v0.0.0-20210711035445-715c2860da7e // indirect
