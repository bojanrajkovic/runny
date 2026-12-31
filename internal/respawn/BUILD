load("@rules_go//go:def.bzl", "go_library", "go_test")

go_library(
    name = "respawn",
    srcs = ["respawn.go"],
    importpath = "github.com/bojanrajkovic/runny/internal/respawn",
    visibility = ["//:__subpackages__"],
    deps = ["@net_howett_plist//:plist"],
)

go_test(
    name = "respawn_test",
    srcs = ["respawn_test.go"],
    embed = [":respawn"],
    deps = ["@net_howett_plist//:plist"],
)
