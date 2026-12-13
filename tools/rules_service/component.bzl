# SPDX-FileCopyrightText: 2026 Nikolay Govorov
# SPDX-License-Identifier: BSD-3-Clause

"""Package a Mirum component archive: manifest.json and one directory per part.

A component is installed and delivered as a unit. Each part is a directory with
the files of one process, and the manifest names the command that starts it,
relative to the archive root. The manifest also records the component's
identity, platform and stamped build version, so installers can verify an
archive without relying on its file name. A bundle names each archive after
that identity. The release manifest lists its checksum.
"""

load("@rules_pkg//pkg:mappings.bzl", "pkg_attributes", "pkg_filegroup", "pkg_files", "strip_prefix")
load("@rules_pkg//pkg:tar.bzl", "pkg_tar")
load("//tools:platforms.bzl", "ARCH", "OS")

KINDS = ["engine", "monitor", "driver"]

def _manifest_impl(ctx):
    parts = {}
    for part, command in ctx.attr.parts.items():
        if not part or "/" in part or "\\" in part or part in [".", ".."]:
            fail("component part must be a directory name: " + part)
        if not command:
            fail("component part needs a command: " + part)

        # Commands name the executable without an extension, like service().
        if ctx.attr.os == "windows":
            command = [command[0] + ".exe"] + command[1:]
        parts[part] = command
    template = ctx.actions.declare_file(ctx.label.name + "/manifest.template.json")
    ctx.actions.write(template, json.encode({
        "abi": ctx.attr.abi,
        "arch": ctx.attr.arch,
        "kind": ctx.attr.kind,
        "name": ctx.attr.component or ctx.attr.kind,
        "os": ctx.attr.os,
        "parts": parts,
    }))
    output = ctx.actions.declare_file(ctx.label.name + "/manifest.json")
    ctx.actions.run(
        executable = ctx.executable._tool,
        arguments = [
            "--template",
            template.path,
            "--status",
            ctx.info_file.path,
            "--output",
            output.path,
        ],
        inputs = [template, ctx.info_file],
        outputs = [output],
        mnemonic = "ComponentManifest",
        progress_message = "Writing component manifest %{label}",
    )
    return [DefaultInfo(files = depset([output]))]

component_manifest = rule(
    implementation = _manifest_impl,
    attrs = {
        "abi": attr.string(mandatory = True, values = ["gnu", "musl", "any"]),
        "arch": attr.string(mandatory = True, values = ["amd64", "arm64"]),
        "component": attr.string(doc = "Component name; defaults to kind for singleton components."),
        "kind": attr.string(mandatory = True, values = KINDS),
        "os": attr.string(mandatory = True, values = ["linux", "darwin", "windows"]),
        "parts": attr.string_list_dict(doc = "Part directory to command; the first word gains .exe on Windows."),
        "_tool": attr.label(default = Label("//tools/rules_service:manifest"), executable = True, cfg = "exec"),
    },
    doc = "Write a component manifest.json stamped with the build version and commit.",
)

def component(name, kind, parts = {}, component = None, abi = "any", license = None, tags = [], visibility = None):
    """Build a component archive for the target platform.

    Args:
        name: Archive target name; the archive is NAME.tar.gz.
        kind: Component kind: engine, monitor or driver.
        parts: Part directory name to (files, command). files are rules_pkg
            mappings placed under the part directory; command is relative to
            the archive root, naming the executable without .exe.
        component: Component name; defaults to kind.
        abi: Required C library ABI: gnu, musl or any.
        license: Optional license file placed at the archive root as LICENSE.
        tags: Tags applied to all generated targets.
        visibility: Visibility of the archive target.
    """
    component_manifest(
        name = name + "_manifest",
        kind = kind,
        component = component,
        os = OS,
        arch = ARCH,
        abi = abi,
        parts = {part: command for part, (_files, command) in parts.items()},
        tags = tags,
        visibility = ["//visibility:private"],
    )
    root = [":" + name + "_manifest"]
    if license:
        root.append(license)
    pkg_files(
        name = name + "_root",
        srcs = root,
        attributes = pkg_attributes(mode = "0644"),
        renames = {license: "LICENSE"} if license else {},
        strip_prefix = strip_prefix.files_only(),
        tags = tags,
        visibility = ["//visibility:private"],
    )
    srcs = [":" + name + "_root"]
    for part, (files, _command) in parts.items():
        pkg_filegroup(
            name = name + "_part_" + part,
            srcs = files,
            prefix = part,
            tags = tags,
            visibility = ["//visibility:private"],
        )
        srcs.append(":" + name + "_part_" + part)
    pkg_tar(
        name = name,
        srcs = srcs,
        allow_duplicates_with_different_content = False,
        extension = "tar.gz",
        mode = "",
        package_dir = ".",
        stamp = 0,
        tags = tags,
        visibility = visibility,
    )

def _bundle_impl(ctx):
    output = ctx.actions.declare_directory(ctx.label.name)
    archives = ctx.files.components
    args = ctx.actions.args()
    args.add("--status", ctx.info_file)
    args.add("--os", ctx.attr.os)
    args.add("--arch", ctx.attr.arch)
    args.add("--output", output.path)
    args.add_all(archives)
    ctx.actions.run(
        executable = ctx.executable._tool,
        arguments = [args],
        inputs = archives + [ctx.info_file],
        outputs = [output],
        mnemonic = "ComponentBundle",
        progress_message = "Bundling component archives %{label}",
    )
    return [DefaultInfo(files = depset([output]))]

bundle = rule(
    implementation = _bundle_impl,
    attrs = {
        "arch": attr.string(mandatory = True, values = ["amd64", "arm64"]),
        "components": attr.label_list(allow_files = [".tar.gz"], mandatory = True),
        "os": attr.string(mandatory = True, values = ["linux", "darwin", "windows"]),
        "_tool": attr.label(default = Label("//tools/rules_service:bundle"), executable = True, cfg = "exec"),
    },
    doc = """Collect one platform's component archives into a bundle directory.

    The directory holds each archive under the name derived from its manifest
    and a platform manifest with checksums.
    """,
)

def _platforms_impl(_settings, _attr):
    return {
        platform: {"//command_line_option:platforms": ["//tools:" + platform]}
        for os in ["linux", "darwin", "windows"]
        for arch in ["amd64", "arm64"]
        for platform in [os + "_" + arch]
    }

_platforms = transition(
    implementation = _platforms_impl,
    inputs = [],
    outputs = ["//command_line_option:platforms"],
)

def _crossbundle_impl(ctx):
    outputs = []
    for platform, target in ctx.split_attr.bundle.items():
        # Give each configured bundle a stable path outside the configuration hash.
        output = ctx.actions.declare_directory("bundles/" + platform)
        ctx.actions.symlink(output = output, target_file = target.files.to_list()[0])
        outputs.append(output)
    return [DefaultInfo(files = depset(outputs))]

crossbundle = rule(
    implementation = _crossbundle_impl,
    attrs = {
        "bundle": attr.label(cfg = _platforms, mandatory = True),
        "_allowlist_function_transition": attr.label(default = "@bazel_tools//tools/allowlists/function_transition_allowlist"),
    },
    doc = "Build the same component bundle for every supported target platform.",
)
