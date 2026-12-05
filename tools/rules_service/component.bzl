# SPDX-FileCopyrightText: 2026 Nikolay Govorov
# SPDX-License-Identifier: BSD-3-Clause

"""Package a Mirum component archive: manifest.json and one directory per part.

A component is installed and delivered as a unit. Each part is a directory with
the files of one process, and the manifest names the command that starts it,
relative to the archive root. The manifest also records the component's
identity, platform and stamped build version, so installers can verify an
archive without relying on its file name. A release names each archive after
that identity and lists its checksum.
"""

load("@rules_pkg//pkg:mappings.bzl", "pkg_attributes", "pkg_filegroup", "pkg_files", "strip_prefix")
load("@rules_pkg//pkg:tar.bzl", "pkg_tar")
load("//tools:platforms.bzl", "ARCH", "OS")

KINDS = ["controller", "monitor", "provider"]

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
        kind: Component kind: controller, monitor or provider.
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

def _release_impl(ctx):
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
        mnemonic = "ComponentRelease",
        progress_message = "Collecting release archives %{label}",
    )
    return [DefaultInfo(files = depset([output]))]

release = rule(
    implementation = _release_impl,
    attrs = {
        "arch": attr.string(mandatory = True, values = ["amd64", "arm64"]),
        "components": attr.label_list(allow_files = [".tar.gz"], mandatory = True),
        "os": attr.string(mandatory = True, values = ["linux", "darwin", "windows"]),
        "_tool": attr.label(default = Label("//tools/rules_service:release"), executable = True, cfg = "exec"),
    },
    doc = """Collect one platform's component archives into a release directory.

    The directory holds each archive under the name derived from its manifest
    and VERSION.
    """,
)
