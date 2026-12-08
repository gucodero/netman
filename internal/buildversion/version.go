package buildversion

import "runtime/debug"

// Netman reports the version of the linked netman module.
func Netman() string {
	info, _ := debug.ReadBuildInfo()
	return netman(info)
}

// netman reports the version linked into the application.
func netman(info *debug.BuildInfo) string {
	const module = "github.com/gucodero/netman"
	if info != nil {
		if info.Main.Path == module && info.Main.Version != "" {
			return info.Main.Version
		}
		for _, dep := range info.Deps {
			if dep.Path == module {
				if dep.Replace != nil {
					dep = dep.Replace
				}
				if dep.Version != "" {
					return dep.Version
				}
				break
			}
		}
	}
	return "(devel)"
}
