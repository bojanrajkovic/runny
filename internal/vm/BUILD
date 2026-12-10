load("@rules_go//go:def.bzl", "go_library", "go_test")

go_library(
    name = "vm",
    srcs = [
        "await.go",
        "hcs_windows.go",
        "leases.go",
        "macosversion.go",
        "macosversion_darwin.go",
        "neighbortable.go",
        "neighbortable_windows.go",
        "netfixup.go",
        "netfixup_windows.go",
        "reap_windows.go",
        "sizing.go",
        "stop.go",
        "vm.go",
        "vz_darwin.go",
        "watch.go",
    ],
    importpath = "github.com/bojanrajkovic/runny/internal/vm",
    visibility = ["//:__subpackages__"],
    deps = [
        "//internal/bounded",
        "//internal/tart",
    ] + select({
        "@rules_go//go/platform:darwin": [
            "@com_github_code_hex_vz_v4//:vz",
            "@org_golang_x_sys//unix",
        ],
        "@rules_go//go/platform:ios": [
            "@com_github_code_hex_vz_v4//:vz",
            "@org_golang_x_sys//unix",
        ],
        "@rules_go//go/platform:windows": [
            "//internal/obs",
            "//internal/winhcs/hcn",
            "//internal/winhcs/hcs",
            "//internal/winhcs/hcs/schema2",
            "//internal/winhcs/osversion",
            "@com_github_microsoft_go_winio//:go-winio",
            "@org_golang_x_sys//windows",
        ],
        "//conditions:default": [],
    }),
)

go_test(
    name = "vm_test",
    srcs = [
        "await_test.go",
        "hcs_windows_test.go",
        "leases_test.go",
        "macosversion_test.go",
        "neighbortable_test.go",
        "netfixup_test.go",
        "netfixup_windows_test.go",
        "reap_windows_test.go",
        "sizing_test.go",
        "stop_test.go",
        "watch_test.go",
    ],
    embed = [":vm"],
    deps = [
        "//internal/bounded",
        "//internal/tart",
    ] + select({
        "@rules_go//go/platform:windows": [
            "//internal/obs",
        ],
        "//conditions:default": [],
    }),
)
