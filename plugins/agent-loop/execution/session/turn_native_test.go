package session

import (
	"os"
	"path/filepath"
	"testing"
)

// The model and the append-only tool are independent executables. None of
// these fixtures know the operation ID or suppress duplicate requests.
func installStreamTool(t *testing.T, work string) {
	t.Helper()
	const cli = `#!/usr/bin/python3
import json, os, subprocess, sys
def send(data):
    print(json.dumps(data), flush=True)
for line in sys.stdin:
    req=json.loads(line)
    if "id" not in req: continue
    method=req.get("method")
    result={}
    if method in ("thread/start","thread/resume"):
        result={"thread":{"id":"fixture"},"model":"fake"}
    if method=="turn/start":
        result={"turn":{"id":"local","status":"inProgress"}}
    send({"id":req["id"],"result":result})
    if method=="turn/start":
        name=os.environ["TEST_CASE"]
        with open(name+".worker","w") as out: out.write(str(os.getppid()))
        with open(name,"a") as out: out.write("prompt\n")
        subprocess.run(["fixture-model",name],check=True)
`
	const model = `#!/usr/bin/python3
import json, os, sys, time, subprocess
name=sys.argv[1]
with open(name,"a") as out: out.write("model\n")
def notify(method,**params):
    print(json.dumps({"method":method,"params":dict(params,turnId="local",threadId="fixture")}),flush=True)
def chunk(value):
    notify("item/agentMessage/delta",itemId="message",delta=value)
notify("turn/started",turn={"id":"local"})
tool=dict(type="commandExecution",id="counter",command="count",status="inProgress")
notify("item/started",item=tool)
subprocess.run(["fixture-tool",name],check=True)
notify("item/completed",item=dict(tool,status="completed",aggregatedOutput="ok"))
notify("item/started",item=dict(type="agentMessage",id="message",text=""))
if name=="primary":
    chunk("\u7532")
    deadline=time.monotonic()+45
    while not os.path.isfile("release"):
        if time.monotonic()>=deadline or os.getppid()==1: sys.exit(1)
        time.sleep(0.01)
    for letter in "\u4e59\u4e59\u4e19": chunk(letter)
elif name=="delivery":
    chunk("answer")
else:
    chunk("neighbor")
if name=="delivery":
    usage={"inputTokens":17,"outputTokens":5}
    notify("thread/tokenUsage/updated",tokenUsage={"total":usage,"last":usage})
notify("turn/completed",turn={"id":"local","status":"completed"})
`
	for name, data := range map[string]string{"codex": cli, "fixture-model": model, "fixture-tool": "#!/bin/sh\nprintf 'tool\\n' >> \"$1\"\n"} {
		if err := os.WriteFile(filepath.Join(filepath.Dir(work), name), []byte(data), 0700); err != nil {
			t.Fatal(err)
		}
	}
}
