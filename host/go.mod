module github.com/gamebridge/host

go 1.24

require (
	fyne.io/systray v1.11.0
	github.com/skip2/go-qrcode v0.0.0-20200617195104-da1b6568686e
	golang.org/x/sys v0.30.0
)

require github.com/godbus/dbus/v5 v5.1.0 // indirect

// Vendored from GitHub mirrors so the build works offline / behind restrictive networks.
replace (
	fyne.io/systray => ./third_party/systray
	golang.org/x/sys => ./third_party/xsys
	github.com/godbus/dbus/v5 => ./third_party/dbus
	github.com/skip2/go-qrcode => ./third_party/qrcode
)
