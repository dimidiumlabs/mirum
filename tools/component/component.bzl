# SPDX-FileCopyrightText: 2026 Nikolay Govorov
# SPDX-License-Identifier: BSD-3-Clause

"""Package a Mirum component archive: manifest.json and one uncompressed tar per part.

A component is installed and delivered as a unit. Each <part>.tar holds the
files of one process. The manifest names its command relative to that tar's root.
It also records the component's identity, platform and stamped build version,
so installers can verify an archive without relying on its file name. The
release manifest lists its checksum.
"""

load("@rules_pkg//pkg:mappings.bzl", "pkg_attributes", "pkg_files", "strip_prefix")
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

        # Commands name the executable without a platform extension.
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
        "product": ctx.attr.product,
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

_component_manifest = rule(
    implementation = _manifest_impl,
    attrs = {
        "abi": attr.string(mandatory = True, values = ["gnu", "musl", "any"]),
        "arch": attr.string(mandatory = True, values = ["amd64", "arm64"]),
        "component": attr.string(doc = "Component name; defaults to kind for singleton components."),
        "kind": attr.string(mandatory = True, values = KINDS),
        "os": attr.string(mandatory = True, values = ["linux", "darwin", "windows"]),
        "parts": attr.string_list_dict(doc = "Part name to command; the first word gains .exe on Windows."),
        "product": attr.string(mandatory = True),
        "_tool": attr.label(default = Label("//tools/component:manifest"), executable = True, cfg = "exec"),
    },
    doc = "Write a component manifest.json stamped with the build version and commit.",
)

def component(name, kind, prefix, parts = {}, component = None, product = "mirum", abi = "any", license = None, tags = [], visibility = None):
    """Build a component archive for the target platform.

    Args:
        name: Archive target name.
        kind: Component kind: engine, monitor or driver.
        prefix: Archive basename before the bundle adds platform and version.
        parts: Part name to (files, command). Each <part>.tar contains the given
            rules_pkg mappings. The command is relative to its root and names
            the executable without .exe.
        component: Component name; defaults to kind.
        product: Product publishing this archive.
        abi: Required C library ABI: gnu, musl or any.
        license: Optional license file placed at the archive root as LICENSE.
        tags: Tags applied to all generated targets.
        visibility: Visibility of the archive target.
    """
    _component_manifest(
        name = name + "_manifest",
        kind = kind,
        component = component,
        product = product,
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
    for part, (part_files, _command) in parts.items():
        pkg_tar(
            name = name + "_part_" + part,
            out = name + "/" + part + ".tar",
            srcs = part_files,
            allow_duplicates_with_different_content = False,
            mode = "",
            package_dir = ".",
            stamp = 0,
            tags = tags,
            visibility = ["//visibility:private"],
        )
        root.append(":" + name + "_part_" + part)
    pkg_files(
        name = name + "_root",
        srcs = root,
        attributes = pkg_attributes(mode = "0644"),
        renames = {license: "LICENSE"} if license else {},
        strip_prefix = strip_prefix.files_only(),
        tags = tags,
        visibility = ["//visibility:private"],
    )
    pkg_tar(
        name = name,
        out = prefix + ".tar.gz",
        srcs = [":" + name + "_root"],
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
    args = ctx.actions.args()
    args.add("--status", ctx.info_file)
    args.add("--product", ctx.attr.product)
    args.add("--os", ctx.attr.os)
    args.add("--arch", ctx.attr.arch)
    args.add("--output", output.path)
    args.add_all(ctx.files.components)
    ctx.actions.run(
        executable = ctx.executable._tool,
        arguments = [args],
        inputs = ctx.files.components + [ctx.info_file],
        outputs = [output],
        mnemonic = "ComponentBundle",
        progress_message = "Bundling component archives %{label}",
    )
    return [DefaultInfo(files = depset([output]))]

_bundle = rule(
    implementation = _bundle_impl,
    attrs = {
        "arch": attr.string(mandatory = True, values = ["amd64", "arm64"]),
        "components": attr.label_list(
            allow_files = [".tar.gz"],
            mandatory = True,
            allow_empty = False,
            doc = "Component archive targets.",
        ),
        "os": attr.string(mandatory = True, values = ["linux", "darwin", "windows"]),
        "product": attr.string(mandatory = True),
        "_tool": attr.label(default = Label("//tools/component:bundle"), executable = True, cfg = "exec"),
    },
    doc = """Collect one platform's component archives into a bundle directory.

    The directory holds each archive under its configured prefix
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
        output = ctx.actions.declare_directory(target.label.name + "s/" + platform)
        ctx.actions.symlink(output = output, target_file = target.files.to_list()[0])
        outputs.append(output)
    return [DefaultInfo(files = depset(outputs))]

_crossbundle = rule(
    implementation = _crossbundle_impl,
    attrs = {
        "bundle": attr.label(cfg = _platforms, mandatory = True),
        "_allowlist_function_transition": attr.label(default = "@bazel_tools//tools/allowlists/function_transition_allowlist"),
    },
    doc = "Build the same component bundle for every supported target platform.",
)

def bundle(name, components, product = "mirum", tags = [], visibility = None):
    """Declare a platform bundle and its cross-platform aggregate.

    Args:
        name: Platform target name. Its aggregate is named "cross" + name.
        components: Component archive targets.
        product: Product in the release manifest.
        tags: Tags for both targets.
        visibility: Visibility of the platform bundle.
    """
    _bundle(
        name = name,
        os = OS,
        arch = ARCH,
        product = product,
        components = components,
        tags = tags,
        visibility = visibility,
    )
    _crossbundle(
        name = "cross" + name,
        bundle = ":" + name,
        tags = tags,
    )

def manifest_path(file):
    """Select manifest files from expanded bundles and staged CI inputs."""

    # Expand tree artifacts from local producers alongside staged JSON files.
    return file.path if file.basename.endswith(".json") else None

def _release_impl(ctx):
    output = ctx.actions.declare_directory(ctx.label.name)
    args = ctx.actions.args()
    args.add("--status", ctx.info_file)
    args.add("--product", ctx.attr.product)
    args.add("--output", output.path)
    args.add_all(ctx.files.manifests, map_each = manifest_path)
    ctx.actions.run(
        executable = ctx.executable._tool,
        arguments = [args],
        inputs = ctx.files.manifests + [ctx.info_file],
        outputs = [output],
        mnemonic = "ReleaseManifest",
        progress_message = "Merging release manifests %{label}",
    )
    return [DefaultInfo(files = depset([output]))]

release = rule(
    implementation = _release_impl,
    doc = "Merge artifact manifests and write manifest.json for signing.",
    attrs = {
        "manifests": attr.label_list(allow_files = True, mandatory = True),
        "product": attr.string(default = "mirum"),
        "_tool": attr.label(default = Label("//tools/component:release"), executable = True, cfg = "exec"),
    },
)
