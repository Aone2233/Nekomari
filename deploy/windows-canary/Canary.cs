using System;
using System.Diagnostics;
using System.IO;
using System.Linq;
using System.Runtime.InteropServices;
using System.Security.AccessControl;
using System.Security.Cryptography;
using System.Security.Principal;
using System.Text;
using System.Text.RegularExpressions;
using System.Threading;

internal static class Canary {
    const string TaskName = "nekomari-agent";
    const string Old = "abfae90895150d0472d733a9c6f244659a5641f581b04c19112d3ba3a6ee0a2a";
    const string New = "7ee558dac9b5bd24785e385823105439e64ba891a5cb5e61f1bac36f6fa8e9b1";
    static readonly string Base = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.ProgramFiles), "Nekomari-Agent-v1.8.7");
    static readonly string Live = Path.Combine(Base, "komari-agent-windows-amd64.exe");
    static readonly string Job = Path.GetDirectoryName(typeof(Canary).Assembly.Location);
    static dynamic task;

    static void Require(bool ok, string message) {
        if (!ok) throw new InvalidOperationException(message);
    }

    static bool Trusted(string sid) { return sid == "S-1-5-18" || sid == "S-1-5-32-544"; }

    static void Private(string path, bool protect = false) {
        var attributes = File.GetAttributes(path);
        Require((attributes & FileAttributes.ReparsePoint) == 0, "unexpected reparse point");
        FileSystemSecurity acl = (attributes & FileAttributes.Directory) != 0
            ? (FileSystemSecurity)Directory.GetAccessControl(path) : File.GetAccessControl(path);
        var sid = typeof(SecurityIdentifier);
        Require(Trusted(acl.GetOwner(sid).Value) && (!protect || acl.AreAccessRulesProtected), "unexpected owner or inheritance");
        var rules = acl.GetAccessRules(true, true, sid).Cast<FileSystemAccessRule>().ToArray();
        Require(rules.Length >= 2 && rules.All(rule => Trusted(rule.IdentityReference.Value)), "unexpected access rules");
        foreach (string required in new[] { "S-1-5-18", "S-1-5-32-544" })
            Require(rules.Any(rule => rule.IdentityReference.Value == required && rule.AccessControlType == AccessControlType.Allow), "missing trusted principal");
    }

    static string Digest(string path) {
        Private(path);
        using (var stream = File.OpenRead(path)) using (var hash = SHA256.Create())
            return BitConverter.ToString(hash.ComputeHash(stream)).Replace("-", "").ToLowerInvariant();
    }

    static string InJob(string name) { return Path.Combine(Job, name); }

    static void Mark(string name, string value) {
        string temp = InJob(name + ".tmp");
        using (var stream = new FileStream(temp, FileMode.CreateNew, FileAccess.Write, FileShare.None)) {
            byte[] bytes = System.Text.Encoding.ASCII.GetBytes(value);
            stream.Write(bytes, 0, bytes.Length); stream.Flush(true);
        }
        File.Move(temp, InJob(name));
    }

    static bool SamePath(string left, string right) { return String.Equals(left, right, StringComparison.OrdinalIgnoreCase); }

    static void Diagnostic(string phase, Exception error) {
        try { File.AppendAllText(InJob("diagnostic.txt"), phase + ": " + error.GetType().Name + ": " + error.Message + Environment.NewLine); }
        catch (IOException) { Console.Error.WriteLine("Could not write diagnostic"); }
    }

    static string Definition() {
        dynamic definition = task.Definition;
        string user = definition.Principal.UserId;
        Require((user == "S-1-5-18" || String.Equals(user, "SYSTEM", StringComparison.OrdinalIgnoreCase)) && definition.Actions.Count == 1, "unexpected task principal or actions");
        dynamic action = definition.Actions.Item(1);
        Require(action.Type == 0 && SamePath(action.Path, Live) && SamePath(action.WorkingDirectory, Base), "unexpected task action");
        return (string)task.Xml + "\n" + (string)task.GetSecurityDescriptor(7);
    }

    [DllImport("kernel32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
    static extern bool QueryFullProcessImageName(IntPtr process, int flags, StringBuilder path, ref int size);

    static int Pid() {
        var items = Process.GetProcessesByName(Path.GetFileNameWithoutExtension(Live));
        try {
            if (items.Length == 0) return 0;
            Require(items.Length == 1, "ambiguous Agent process");
            var path = new StringBuilder(32768); int size = path.Capacity;
            Require(QueryFullProcessImageName(items[0].Handle, 0, path, ref size) && SamePath(path.ToString(), Live), "unexpected Agent executable");
            return items[0].Id;
        } finally { foreach (var item in items) item.Dispose(); }
    }

    static void Wait(Func<bool> ready, string message) {
        var clock = Stopwatch.StartNew();
        while (!ready()) { Require(clock.Elapsed.TotalSeconds < 30, message); Thread.Sleep(250); }
    }

    static void Stop() {
        if ((int)task.State != 3) task.Stop(0);
        Wait(() => {
            if ((int)task.State != 3) return false;
            var items = Process.GetProcessesByName(Path.GetFileNameWithoutExtension(Live));
            try { return items.Length == 0; } finally { foreach (var item in items) item.Dispose(); }
        }, "Agent stop deadline");
    }

    static int Start() {
        task.Run(null);
        Wait(() => (int)task.State == 4 && Pid() > 0, "Agent start deadline");
        return Pid();
    }

    static int Run(int expectedPid, int seconds, bool probe) {
        Require(WindowsIdentity.GetCurrent().IsSystem, "guard must run as SYSTEM");
        Require(SamePath(Path.GetDirectoryName(Job), Base) && Regex.IsMatch(Path.GetFileName(Job), @"^\.canary-v1812-[0-9a-f]{16}$"), "not a protected canary directory");
        Private(Base, true); Private(Job); Private(typeof(Canary).Assembly.Location);
        dynamic scheduler = Activator.CreateInstance(Type.GetTypeFromProgID("Schedule.Service", true));
        scheduler.Connect(); task = scheduler.GetFolder(@"\").GetTask(TaskName);
        using (var exclusive = new FileStream(Path.Combine(Base, ".canary.lock"), FileMode.OpenOrCreate, FileAccess.ReadWrite, FileShare.None)) {
            string config = Definition(), candidate = InJob("candidate.exe"), previous = InJob("previous.exe");
            Require((int)task.State == 4 && Pid() == expectedPid && Digest(Live) == Old && Digest(candidate) == New, "preflight mismatch");
            foreach (string name in new[] { "previous.exe", "replaced.exe", "restore.exe", "failed.exe", "swapped", "accept", "abort", "accepted", "rolled-back" })
                Require(!File.Exists(InJob(name)), "transaction directory already used");
            if (probe) { Mark("preflight", "ok"); return 0; }
            Require(File.ReadAllText(InJob("preflight")) == "ok", "missing SYSTEM preflight");
            File.Copy(Live, previous); Require(Digest(previous) == Old && Definition() == config && Pid() == expectedPid, "rollback preparation failed");
            try {
                Stop(); File.Replace(candidate, Live, InJob("replaced.exe"));
                Require(Digest(Live) == New, "replacement digest mismatch");
                int next = Start(); Require(next != expectedPid, "unchanged PID"); Mark("swapped", next.ToString());
                var clock = Stopwatch.StartNew();
                while (!File.Exists(InJob("accept")) && !File.Exists(InJob("abort")) && clock.Elapsed.TotalSeconds < seconds) Thread.Sleep(250);
                Require(clock.Elapsed.TotalSeconds < seconds && !File.Exists(InJob("abort")) && File.ReadAllText(InJob("accept")) == next.ToString(), "no valid acceptance");
                Require((int)task.State == 4 && Pid() == next && Definition() == config && Digest(Live) == New && Digest(previous) == Old, "acknowledgement mismatch");
                Mark("accepted", next.ToString()); return 0;
            } catch (Exception error) {
                Diagnostic("transaction", error);
                string live = Digest(Live);
                Require((live == New || live == Old) && Digest(previous) == Old && Definition() == config, "unsafe rollback state");
                if (live == New) {
                    Stop(); File.Copy(previous, InJob("restore.exe"));
                    Require(Digest(InJob("restore.exe")) == Old, "rollback copy mismatch");
                    File.Replace(InJob("restore.exe"), Live, InJob("failed.exe"));
                }
                if ((int)task.State != 4) Start();
                Require((int)task.State == 4 && Pid() > 0 && Definition() == config && Digest(Live) == Old, "rollback verification failed");
                Mark("rolled-back", Pid().ToString()); return 2;
            }
        }
    }

    static int Main(string[] args) {
        int pid, seconds;
        if (args.Length != 3 || (args[0] != "probe" && args[0] != "run") || !Int32.TryParse(args[1], out pid) || pid < 1 || !Int32.TryParse(args[2], out seconds) || seconds < 8 || seconds > 900) return 64;
        try { return Run(pid, seconds, args[0] == "probe"); }
        catch (Exception error) {
            Console.Error.WriteLine(error.Message);
            if (SamePath(Path.GetDirectoryName(Job), Base) && Regex.IsMatch(Path.GetFileName(Job), @"^\.canary-v1812-[0-9a-f]{16}$")) {
                Private(Base, true); Private(Job); Diagnostic("guard", error);
            }
            return 1;
        }
    }
}
