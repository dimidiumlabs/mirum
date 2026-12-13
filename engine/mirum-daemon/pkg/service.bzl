# SPDX-FileCopyrightText: 2026 Nikolay Govorov
# SPDX-License-Identifier: BSD-3-Clause

"""Generate service definitions and lifecycle hooks for mirum-daemon."""

load("@rules_pkg//pkg:providers.bzl", "PackageFilegroupInfo", "PackageFilesInfo")
load(":pkg/scripts.bzl", "script_substitutions")

def _xml(value):
    return value.replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;").replace('"', "&quot;").replace("'", "&apos;")

def _shell(value):
    return "'" + value.replace("'", "'\"'\"'") + "'"

def _systemd(value):
    return '"' + value.replace("\\", "\\\\").replace('"', '\\"').replace("%", "%%").replace("$", "$$") + '"'

def _identifier(value, field):
    if not value or value[0] not in "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789":
        fail(field + " must start with a letter or digit")
    for char in value.elems():
        if char not in "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-":
            fail(field + " may contain only letters, digits, underscores and hyphens")

def _service_files_impl(ctx):
    name = ctx.attr.service or ctx.label.name
    user = ctx.attr.user or name
    group = ctx.attr.group or user
    executable = ctx.attr.executable or name
    service_user = "root" if ctx.attr.privileged else user
    for field, value in [("service", name), ("user", user), ("group", group), ("executable", executable)]:
        _identifier(value, field)
    for value in ctx.attr.args + [ctx.attr.description, ctx.attr.prefix]:
        if "\n" in value or "\r" in value or "\000" in value:
            fail("service settings must not contain newlines or NUL")
    if not ctx.attr.prefix.startswith("/"):
        fail("prefix must be an absolute Unix path")
    prefix = ctx.attr.prefix.rstrip("/")
    binary = prefix + "/bin/" + executable

    # The installed configuration keeps the name of the packaged example.
    config_name = ctx.file.config.basename if ctx.file.config else name + ".json"
    outputs = {}
    mappings = []
    kinds = {"darwin": ["launchd"], "linux": ["systemd", "openrc"], "windows": []}[ctx.attr.os]
    for kind, filename in [("systemd", name + ".systemd"), ("openrc", name + ".alpine"), ("launchd", "io.dimidiumlabs." + name + ".plist")]:
        if kind not in kinds:
            continue
        macos = kind == "launchd"
        config = (prefix + "/etc/" if macos else "/etc/") + name + "/" + config_name

        # The GitHub runner passes script paths to the shell unquoted, so job
        # directories, and with them the state, must not contain spaces.
        state = (prefix + "/var/" if macos else "/var/lib/") + name
        log = ("/Library/Logs/" if macos else "/var/log/") + name
        args = [arg.replace("{config}", config) for arg in ctx.attr.args]
        if kind == "systemd":
            substitutions = {
                "@COMMAND@": " ".join([_systemd(arg) for arg in [binary] + args]),
                "@DESCRIPTION@": ctx.attr.description.replace("%", "%%"),
                "@GROUP@": "root" if ctx.attr.privileged else group,
                "@STATE@": state.replace("%", "%%"),
                "@USER@": service_user,
            }
        elif kind == "openrc":
            substitutions = {
                "@ARGUMENTS@": _shell(" ".join([_shell(arg) for arg in args])),
                "@DESCRIPTION@": _shell(ctx.attr.description),
                "@EXECUTABLE@": _shell(binary),
                "@LOG@": _shell(log),
                "@OWNER@": _shell("root:0" if ctx.attr.privileged else user + ":" + group),
                "@REQUIRED_FILES@": "required_files=" + _shell(config) if any(["{config}" in arg for arg in ctx.attr.args]) else "",
                "@STATE@": _shell(state),
                "@STDERR@": _shell(log + "/stderr.log"),
                "@STDOUT@": _shell(log + "/stdout.log"),
            }
        else:  # launchd
            substitutions = {
                "@ARGUMENTS@": "\n".join(["    <string>" + _xml(arg) + "</string>" for arg in [binary] + args]),
                "@GROUP@": _xml("wheel" if ctx.attr.privileged else group),
                "@LABEL@": _xml("io.dimidiumlabs." + name),
                "@LOG@": _xml(log),
                "@STATE@": _xml(state),
                "@USER@": _xml(service_user),
            }
        output = ctx.actions.declare_file(ctx.label.name + "/" + filename)
        ctx.actions.expand_template(
            template = getattr(ctx.file, "_" + kind),
            output = output,
            substitutions = substitutions,
            is_executable = kind == "openrc",
        )
        outputs[kind] = depset([output])
        mappings.append((PackageFilesInfo(
            dest_src_map = {"services/" + filename: output},
            attributes = {"mode": "0755" if kind == "openrc" else "0644"},
        ), ctx.label))
    scripts = []
    if ctx.attr.os != "windows":
        settings = script_substitutions(
            name = name,
            config = config_name,
            user = user,
            group = group,
            description = ctx.attr.description,
            prefix = prefix,
            os = ctx.attr.os,
            arch = ctx.attr.arch,
            privileged = ctx.attr.privileged,
        )
        for source in getattr(ctx.files, "_" + ctx.attr.os + "_scripts"):
            output = ctx.actions.declare_file(ctx.label.name + "/scripts/" + source.basename)
            ctx.actions.expand_template(
                template = source,
                output = output,
                substitutions = settings,
                is_executable = True,
            )
            scripts.append(output)
    if scripts:
        mappings.append((PackageFilesInfo(
            dest_src_map = {"scripts/" + script.basename: script for script in scripts},
            attributes = {"mode": "0755"},
        ), ctx.label))
    outputs["scripts"] = depset(scripts)
    return [
        DefaultInfo(files = depset(transitive = outputs.values())),
        OutputGroupInfo(**outputs),
        PackageFilegroupInfo(pkg_files = mappings, pkg_dirs = [], pkg_symlinks = []),
    ]

service_files = rule(
    implementation = _service_files_impl,
    attrs = {
        "arch": attr.string(mandatory = True, values = ["amd64", "arm64"]),
        "args": attr.string_list(doc = "Arguments; {config} expands to the OS-specific configuration path, named after config or the service."),
        "config": attr.label(allow_single_file = True),
        "description": attr.string(mandatory = True, doc = "Human-readable service description."),
        "executable": attr.string(doc = "Binary basename, without .exe; defaults to service."),
        "group": attr.string(doc = "Unix service group; defaults to user."),
        "os": attr.string(mandatory = True, values = ["linux", "darwin", "windows"]),
        "prefix": attr.string(default = "/usr/local", doc = "Unix installation prefix for the binary and macOS configuration."),
        "privileged": attr.bool(doc = "Run the Unix daemon as root; user/group still provision the unprivileged child account."),
        "service": attr.string(doc = "Service ID and base filename; defaults to the target name."),
        "user": attr.string(doc = "Unix service user; defaults to service."),
        "_darwin_scripts": attr.label(default = Label(":darwin_script_templates"), allow_files = True),
        "_launchd": attr.label(default = Label(":pkg/templates/launchd.tpl"), allow_single_file = True),
        "_linux_scripts": attr.label(default = Label(":linux_script_templates"), allow_files = True),
        "_openrc": attr.label(default = Label(":pkg/templates/openrc.tpl"), allow_single_file = True),
        "_systemd": attr.label(default = Label(":pkg/templates/systemd.tpl"), allow_single_file = True),
    },
    doc = "Generate the target platform's service definitions and package hooks.",
)
