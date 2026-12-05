# SPDX-FileCopyrightText: 2026 Nikolay Govorov
# SPDX-License-Identifier: MIT

"""Acquire dependencies, expose upstream sources, and publish the GitHub worker."""

load("@bazel_skylib//rules:expand_template.bzl", "expand_template")
load("@bazel_skylib//rules:write_file.bzl", "write_file")

# Repository BUILD setup declares fixed target names, not a reusable target instance.
# buildifier: disable=unnamed-macro
def runner_sources(version):
    """Declare source inputs and constants for an upstream Runner version.

    Args:
        version: Pinned upstream Runner release version.
    """
    native.exports_files(native.glob(["**"]))
    native.filegroup(
        name = "msbuild_sources",
        srcs = native.glob([
            "Directory.Build.props",
            "Sdk/**",
            "Runner.Sdk/**",
            "Runner.Common/**",
            "Runner.Worker/**",
        ], exclude = ["**/bin/**", "**/obj/**", "Runner.Sdk/BuildConstants.cs"]),
        visibility = ["//visibility:public"],
    )
    platforms = {
        os + "_" + arch: (os, arch)
        for os in ["linux", "osx", "win"]
        for arch in ["x64", "arm64"]
    }
    for platform, (os, arch) in platforms.items():
        native.config_setting(
            name = "constants_" + platform,
            constraint_values = [
                "@platforms//os:" + {"linux": "linux", "osx": "osx", "win": "windows"}[os],
                "@platforms//cpu:" + {"arm64": "aarch64", "x64": "x86_64"}[arch],
            ],
        )
    substitutions = select({
        ":constants_" + platform: {
            "@ARCH@": arch,
            "@OS@": os,
            "@VERSION@": version,
        }
        for platform, (os, arch) in platforms.items()
    })
    write_file(
        name = "constants_template",
        out = "BuildConstants.cs.tpl",
        content = ["""\
namespace GitHub.Runner.Sdk {
    public static class BuildConstants {
        public static class Source {
            public static readonly string CommitHash = "unknown";
        }
        public static class RunnerPackage {
            public static readonly string Version = "@VERSION@";
            public static readonly string PackageName = "@OS@-@ARCH@";
        }
    }
}
"""],
    )
    expand_template(
        name = "build_constants",
        template = ":constants_template",
        out = "BuildConstants.cs",
        substitutions = substitutions,
        visibility = ["//visibility:public"],
    )

_RIDS = ["linux-x64", "linux-arm64", "osx-x64", "osx-arm64", "win-x64", "win-arm64"]

def _feed_impl(ctx):
    for source in ctx.attr.srcs:
        ctx.file(source.name, ctx.read(source))
    ctx.file("Runner.Worker/Mirum/Worker.props", ctx.read(ctx.attr.worker_props))
    for rid in _RIDS:
        result = ctx.execute(
            [
                str(ctx.path(ctx.attr.sdk)),
                "restore",
                "Runner.Worker/Runner.Worker.csproj",
                "--runtime",
                rid,
                "--packages",
                str(ctx.path("packages")),
                "-p:NuGetAudit=false",
                "-p:PublishSingleFile=true",
                "-p:RuntimeIdentifiers=",
                "-p:SelfContained=true",
                "-p:TreatWarningsAsErrors=false",
            ],
            environment = {
                "DOTNET_CLI_HOME": str(ctx.path(".home")),
                "DOTNET_CLI_TELEMETRY_OPTOUT": "1",
                "DOTNET_CLI_USE_MSBUILD_SERVER": "false",
                "MSBUILDDISABLENODEREUSE": "1",
            },
            timeout = 600,
        )
        if result.return_code:
            fail("Restore for " + rid + " failed:\n" + result.stdout + result.stderr)
    ctx.file("BUILD.bazel", 'filegroup(name = "packages", srcs = glob(["packages/**/*.nupkg"]), visibility = ["//visibility:public"])\n')

_feed = repository_rule(
    implementation = _feed_impl,
    attrs = {
        "sdk": attr.label(mandatory = True),
        "srcs": attr.label_list(default = [Label("@actions_runner//:" + path) for path in [
            "Directory.Build.props",
            "NuGet.Config",
            "Sdk/Sdk.csproj",
            "Runner.Sdk/Runner.Sdk.csproj",
            "Runner.Common/Runner.Common.csproj",
            "Runner.Worker/Runner.Worker.csproj",
        ]]),
        "worker_props": attr.label(default = Label("//cmd/provider-github/worker:csharp/Worker.props")),
    },
)

def _dependencies_impl(ctx):
    os = ctx.os.name.lower()
    arm = ctx.os.arch in ["aarch64", "arm64"]
    if os == "mac os x":
        platform = ("aarch64" if arm else "x86_64") + "-apple-darwin"
    elif "windows" in os:
        platform = ("arm64" if arm else "x86_64") + "-pc-windows-msvc"
    else:
        platform = ("arm64" if arm else "x86_64") + "-unknown-linux-gnu"
    _feed(
        name = "msbuild_feed",
        sdk = Label("@dotnet_" + platform + "//:" + ("dotnet.exe" if "windows" in os else "dotnet")),
    )

dependencies = module_extension(
    implementation = _dependencies_impl,
    os_dependent = True,
    arch_dependent = True,
)

def _publish_impl(ctx):
    toolchain = ctx.toolchains["@rules_dotnet//dotnet/toolchain:toolchain_type"]
    name = "channel-test" if ctx.attr.channel_test else "mirum-github-worker"
    output = ctx.actions.declare_file(ctx.label.name + "/" + name + (".exe" if ctx.attr.rid.startswith("win-") else ""))
    args = ctx.actions.args()
    args.use_param_file("@%s", use_always = True)
    args.set_param_file_format("multiline")
    args.add(toolchain.dotnetinfo.runtime_path)
    args.add(output)
    args.add(ctx.attr.rid)
    args.add("true" if ctx.attr.self_contained else "false")
    args.add(ctx.file._version)
    if ctx.attr.channel_test:
        args.add("--channel-test")
    sources = ctx.files._upstream + ctx.files._worker + [ctx.file._protocol, ctx.file._constants]
    if ctx.attr.channel_test:
        sources += ctx.files._tests
    for source in sources:
        if source == ctx.file._protocol:
            destination = "Runner.Worker/Mirum/provider.proto"
        elif source == ctx.file._constants:
            destination = "Runner.Sdk/BuildConstants.cs"
        elif source in ctx.files._worker:
            destination = "Runner.Worker/Mirum/" + source.basename
        elif source in ctx.files._tests:
            destination = "Channel.Tests/" + source.basename
        else:
            destination = source.path.removeprefix(source.owner.workspace_root + "/")
        args.add("--source")
        args.add(source)
        args.add(destination)
    args.add_all(ctx.files._packages, before_each = "--package")
    ctx.actions.run(
        executable = ctx.attr._publish[DefaultInfo].files_to_run,
        arguments = [args],
        inputs = depset(sources + ctx.files._packages + [ctx.file._version]),
        tools = toolchain.default.files,
        outputs = [output],
        mnemonic = "MSBuildPublish",
        progress_message = "Publishing GitHub worker with MSBuild",
    )
    return [DefaultInfo(files = depset([output]), executable = output)]

worker_binary = rule(
    implementation = _publish_impl,
    attrs = {
        "channel_test": attr.bool(default = False),
        "rid": attr.string(mandatory = True),
        "self_contained": attr.bool(default = True),
        "_constants": attr.label(default = "@actions_runner//:build_constants", allow_single_file = True),
        "_packages": attr.label(default = "@msbuild_feed//:packages"),
        "_protocol": attr.label(default = "//internal/provider:provider.proto", allow_single_file = True),
        "_publish": attr.label(default = ":publish", executable = True, cfg = "exec"),
        "_tests": attr.label(default = ":channel_test_sources"),
        "_upstream": attr.label(default = "@actions_runner//:msbuild_sources"),
        "_version": attr.label(default = "@actions_runner//:runnerversion", allow_single_file = True),
        "_worker": attr.label(default = ":worker_sources"),
    },
    executable = True,
    toolchains = ["@rules_dotnet//dotnet/toolchain:toolchain_type"],
)
