// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: MIT

using System;
using System.Collections;
using System.Collections.Generic;
using System.IO;
using System.Reflection;
using System.Threading;
using System.Threading.Tasks;
using GitHub.DistributedTask.Expressions2;
using GitHub.DistributedTask.ObjectTemplating.Tokens;
using GitHub.DistributedTask.Pipelines.ContextData;
using GitHub.DistributedTask.Pipelines.ObjectTemplating;
using GitHub.Runner.Common;
using GitHub.Runner.Worker;
using GitHub.Runner.Worker.Expressions;
using Newtonsoft.Json;

internal static class Program
{
    private sealed class NoTrace : GitHub.DistributedTask.ObjectTemplating.ITraceWriter
    {
        public void Error(string format, params object[] args) { }
        public void Info(string format, params object[] args) { }
        public void Verbose(string format, params object[] args) { }
    }

    private static void Check(bool condition, string message)
    {
        if (!condition) throw new Exception(message);
    }

    private static void CheckEnvironmentUnchanged(IDictionary expected)
    {
        var actual = Environment.GetEnvironmentVariables();
        Check(actual.Count == expected.Count, "runtime configuration changed environment variables");
        foreach (string name in expected.Keys)
            Check(Equals(expected[name], actual[name]), name + " changed during runtime configuration");
    }

    private static HostContext CreateContext(string root, string diag, RunnerSettings settings) =>
        new("Worker", settings: settings, directories: new Dictionary<WellKnownDirectory, string>
        {
            [WellKnownDirectory.Root] = root,
            [WellKnownDirectory.Diag] = diag,
            [WellKnownDirectory.Scripts] = Path.Combine(root, "scripts"),
            [WellKnownDirectory.Externals] = Path.Combine(root, "externals"),
        });

    public static async Task Main(string[] args)
    {
        using var deadline = new CancellationTokenSource(TimeSpan.FromSeconds(30));
        var token = deadline.Token;
        if (args.Length == 3 && args[0] == "--echo-channel")
        {
            var type = typeof(MirumWorkerHost).GetNestedType("InheritedStream", BindingFlags.NonPublic);
            using var stream = (Stream)type.GetMethod("Open").Invoke(null, new object[] { args[1], args[2] });
            await stream.CopyToAsync(stream, token);
            return;
        }
        if (args.Length == 2 && args[0] == "--message-size")
        {
            // Cross-language constants cannot be imported from the Go config package.
            // Check the private limit without exposing a production API for tests.
            var limit = typeof(MirumWorkerHost).GetField("MaxMessageSize", BindingFlags.NonPublic | BindingFlags.Static);
            Check(limit != null && (int)limit.GetRawConstantValue() == int.Parse(args[1]), "Go and C# gRPC limits differ");
        }
        var environment = Environment.GetEnvironmentVariables();
        if (args.Length > 0 && args[0] == "--worker-env")
        {
            Check(await MirumWorkerHost.RunAsync(args[1..]) == 0, "worker transport failed");
            // Only the explicitly requested user environment may change.
            environment["MIRUM_TEST_USER"] = "explicit";
            CheckEnvironmentUnchanged(environment);
            return;
        }
        using (var channel = new MirumWorkerHost("{\"raw\":true}"))
        {
            channel.StartClient("grpc", "grpc");
            channel.Request(MessageType.CancelRequest);
            var first = await channel.ReceiveAsync(token);
            Check(first.MessageType == MessageType.NewJobRequest && first.Body == "{\"raw\":true}", "job must precede an early cancel");
            Check((await channel.ReceiveAsync(token)).MessageType == MessageType.CancelRequest, "cancel mapping");
            using var cancel = new CancellationTokenSource();
            var waiting = channel.ReceiveAsync(cancel.Token);
            cancel.Cancel();
            try { await waiting; throw new Exception("ReceiveAsync ignored cancellation"); }
            catch (OperationCanceledException) { }
            channel.Request(MessageType.RunnerShutdown);
            Check((await channel.ReceiveAsync(token)).MessageType == MessageType.RunnerShutdown, "shutdown mapping");
        }

        string root = Path.Combine(Path.GetTempPath(), "mirum-channel-" + Guid.NewGuid());
        Directory.CreateDirectory(root);
        try
        {
            foreach (string name in new[] { ".runner", ".credentials", ".credentials_rsaparams", ".runner_migrated" })
                File.WriteAllText(Path.Combine(root, name), "invalid legacy configuration");
            var settings = new RunnerSettings { AgentId = 7, AgentName = "channel-test", WorkFolder = "." };
            foreach (var reason in new[] { MessageType.RunnerShutdown, MessageType.OperatingSystemShutdown })
            {
                string diag = Path.Combine(root, reason.ToString());
                using var context = CreateContext(root, diag, settings);
                Check(ReferenceEquals(settings, context.GetService<IConfigurationStore>().GetSettings()), "settings were not passed directly");
                Check(context.GetDirectory(WellKnownDirectory.Diag) == diag, "diagnostics path override lost");
                Check(context.GetDirectory(WellKnownDirectory.Scripts) == Path.Combine(root, "scripts"), "scripts path override lost");
                Check(context.GetDirectory(WellKnownDirectory.Externals) == Path.Combine(root, "externals"), "externals path override lost");
                using var channel = new MirumWorkerHost("{}");
                channel.Initialize(context);
                await channel.ReceiveAsync(token);
                channel.Request(MessageType.CancelRequest);
                await channel.ReceiveAsync(token);
                Check(!context.RunnerShutdownToken.IsCancellationRequested, "job cancel must not shut down the host");
                // Worker consumes only the first stop. A later shutdown must
                // still reach HostContext and escalate that cancellation.
                channel.Request(reason);
                Check(context.RunnerShutdownToken.IsCancellationRequested, "shutdown did not reach HostContext");
                channel.Dispose();
                channel.Request(reason);
            }
            using (var context = CreateContext(root, Path.Combine(root, "early"), settings))
            using (var channel = new MirumWorkerHost("{}"))
            {
                channel.Request(MessageType.RunnerShutdown);
                channel.Initialize(context);
                Check(context.RunnerShutdownToken.IsCancellationRequested, "early shutdown lost during initialization");
            }
            using (var context = CreateContext(root, Path.Combine(root, "expressions"), settings))
            {
                // Upstream passes the execution context only to `if:`. hashFiles
                // in `with:` must still find the job's externals; this root has
                // no Node, so reaching it ends in a failure to start that file.
                var inputs = new MappingToken(null, null, null);
                inputs.Add(new StringToken(null, null, null, "key"),
                    JsonConvert.DeserializeObject<TemplateToken>("{\"type\":3,\"expr\":\"hashFiles('*')\"}"));
                var github = new DictionaryContextData { [PipelineTemplateConstants.Workspace] = new StringContextData(root) };
                var values = new DictionaryContextData { [PipelineTemplateConstants.GitHub] = github };
                var functions = new List<IFunctionInfo> { new FunctionInfo<HashFilesFunction>(PipelineTemplateConstants.HashFiles, 1, byte.MaxValue) };
                var evaluator = new PipelineTemplateEvaluator(new NoTrace(), PipelineTemplateSchemaFactory.GetSchema(), new List<string>());
                string error = "";
                try { evaluator.EvaluateStepInputs(inputs, values, functions); }
                catch (Exception ex) { error = ex.ToString(); }
                Check(error.Contains(Path.Combine(root, "externals")), "hashFiles in step inputs did not use the job's externals: " + error);
            }
            foreach (string reason in new[] { "RunnerShutdown", "OperatingSystemShutdown", "early" })
                Check(Directory.GetFiles(Path.Combine(root, reason), "Worker_*.log").Length == 1, "diagnostics are not isolated per invocation");
            CheckEnvironmentUnchanged(environment);
        }
        finally { Directory.Delete(root, recursive: true); }
    }
}
