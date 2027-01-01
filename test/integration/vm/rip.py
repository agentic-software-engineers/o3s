# Read where each virtual processor of a VM's process executes, from a debugger attached to it.
import lldb, os, time

def __lldb_init_module(debugger, _):
    target = debugger.GetSelectedTarget()
    process = target.GetProcess()
    debugger.SetAsync(False)
    names = [n for n in os.environ.get("HV_REGS", "").split() if "=" in n]
    regs = [(n.split("=")[0], int(n.split("=")[1])) for n in names]
    opts = lldb.SBExpressionOptions()
    opts.SetLanguage(lldb.eLanguageTypeC)
    opts.SetStopOthers(True)
    opts.SetTryAllThreads(False)
    opts.SetTimeoutInMicroSeconds(3000000)
    for n in range(4):
        for thread in process:
            name = thread.GetName() or ""
            if "vcpu" not in name.lower():
                continue
            if n == 0:
                print("thread %s: %s" % (name, " < ".join((f.GetFunctionName() or hex(f.GetPC())) for f in list(thread)[:6])))
            frame = thread.GetFrameAtIndex(0)
            for cpu in range(2):
                out = []
                for reg, number in regs:
                    v = frame.EvaluateExpression("unsigned long long v = 0; int r = ((int (*)(unsigned int, unsigned int, unsigned long long *))hv_vcpu_read_register)(%du, %du, &v); r ? (unsigned long long)0xbad00000 + (r & 0xffff) : v" % (cpu, number), opts)
                    out.append("%s=%s" % (reg, hex(v.GetValueAsUnsigned()) if v.GetError().Success() else str(v.GetError())[:60]))
                print("%s cpu%d %s" % (name[-8:], cpu, " ".join(out)))
        if n < 3:
            debugger.SetAsync(True)
            process.Continue()
            time.sleep(0.3)
            process.Stop()
            debugger.SetAsync(False)
    process.Detach()
