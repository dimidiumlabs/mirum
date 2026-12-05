# SPDX-FileCopyrightText: 2026 Nikolay Govorov
# SPDX-License-Identifier: BSD-3-Clause

"""Package Mirum's Ansible collection with its release artifacts."""

load("@bazel_skylib//rules:common_settings.bzl", "BuildSettingInfo")

def _collection_impl(ctx):
    source = ctx.attr._artifact_source[BuildSettingInfo].value
    if not source:
        fail("Set --//ansible:artifact_source to the release artifact source")
    archive = ctx.actions.declare_file(ctx.label.name + ".tar.gz")
    args = ctx.actions.args()
    args.add("--source", ctx.file._readme.dirname)
    args.add("--manifest", ctx.file._manifest)
    args.add("--artifact-source", source)
    args.add("--license", ctx.file._license)
    args.add("--output", archive)
    args.add_all("--files", ctx.files.srcs)
    ctx.actions.run(
        executable = ctx.attr._packager[DefaultInfo].files_to_run,
        arguments = [args],
        inputs = depset(ctx.files.srcs + [
            ctx.file._readme,
            ctx.file._manifest,
            ctx.file._license,
        ]),
        outputs = [archive],
        mnemonic = "AnsibleCollection",
        progress_message = "Building Mirum Ansible collection",
    )
    return [DefaultInfo(files = depset([archive]))]

collection = rule(
    implementation = _collection_impl,
    attrs = {
        "srcs": attr.label_list(allow_files = True),
        "_artifact_source": attr.label(default = Label("//ansible:artifact_source")),
        "_license": attr.label(default = Label("//:LICENSE"), allow_single_file = True),
        "_manifest": attr.label(default = Label("//:manifest"), allow_single_file = [".json"]),
        "_packager": attr.label(default = Label("//ansible:package"), executable = True, cfg = "exec"),
        "_readme": attr.label(default = Label("//ansible:README.md"), allow_single_file = True),
    },
)
