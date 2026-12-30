# ADR-0007: Build the app without an Xcode project

**Status:** Accepted (2026-06-09)

## Context

Most macOS apps are built from an Xcode project. We don't want to use Xcode as an editor, or to maintain a project file next to the Bazel build.

## Decision

The app is pure SwiftUI. Bazel compiles, signs, and packages it with `rules_apple`, Bazel's build rules for Apple platforms. The repository has no `.xcodeproj`, and nothing generates one.

Machines that build the app still need Xcode installed, because it contains the Swift compiler and the macOS SDK.

## Rejected alternatives

- **Tuist and `xcodebuild`.** Tuist's only job would be to generate the project that we don't want.
- **Swift Package Manager alone.** It builds an executable, but not a signed app bundle with its own `Info.plist`.
- **`rules_xcodeproj`.** It makes Bazel projects easier to use in Xcode, which we don't use.

## Consequences

- SwiftUI previews work only in Xcode, so we don't have them.
