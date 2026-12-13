# SPDX-FileCopyrightText: 2026 Nikolay Govorov
# SPDX-License-Identifier: BSD-3-Clause

"""Package Mirum's Ansible collection with its release artifacts."""

load("@bazel_skylib//rules:common_settings.bzl", "BuildSettingInfo")
load("//tools/component:component.bzl", "manifest_path")

def _collection_impl(ctx):
    if not ctx.files.manifests:
        fail("No prebuilt manifests found in dist/manifests")
    source = ctx.attr._artifact_source[BuildSettingInfo].value
    if not source:
        fail("Set --//ansible:artifact_source to the release mirror")
    output = ctx.actions.declare_directory(ctx.label.name)
    args = ctx.actions.args()
    args.add("--source", ctx.file._readme.dirname)
    args.add_all("--manifests", ctx.files.manifests, map_each = manifest_path)
    args.add("--artifact-source", source)
    args.add("--license", ctx.file._license)
    args.add("--output", output.path)
    args.add_all("--files", ctx.files.srcs)
    ctx.actions.run(
        executable = ctx.attr._packager[DefaultInfo].files_to_run,
        arguments = [args],
        inputs = depset(ctx.files.srcs + ctx.files.manifests + [
            ctx.file._readme,
            ctx.file._license,
        ]),
        outputs = [output],
        mnemonic = "AnsibleCollection",
        progress_message = "Building Mirum Ansible collection",
    )
    return [DefaultInfo(files = depset([output]))]

collection = rule(
    implementation = _collection_impl,
    attrs = {
        "manifests": attr.label_list(allow_files = True, mandatory = True),
        "srcs": attr.label_list(allow_files = True),
        "_artifact_source": attr.label(default = Label("//ansible:artifact_source")),
        "_license": attr.label(default = Label("//:LICENSE"), allow_single_file = True),
        "_packager": attr.label(default = Label("//ansible:package"), executable = True, cfg = "exec"),
        "_readme": attr.label(default = Label("//ansible:README.md"), allow_single_file = True),
    },
)
