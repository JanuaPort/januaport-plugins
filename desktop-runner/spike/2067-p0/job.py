import base64
import hashlib
import json
import runpy
import sys
import time
import types

# Das SDK erwartet eine Socket-Schnittstelle. -u bzw. explizites Flush für Pull.
sdk = runpy.run_path("/sdk.py")
send, recv = sdk["_send"], sdk["_recv"]


def write(data):
    sys.stdout.buffer.write(data)
    sys.stdout.buffer.flush()


send.__globals__["_chan"] = types.SimpleNamespace(
    sendall=write, recv=sys.stdin.buffer.read
)
clock = time.process_time
loads = json.loads
parse = 0.0


def timed_loads(data):
    global parse
    start = clock()
    value = loads(data)
    parse += clock() - start
    return value


sdk["_recv"].__globals__["json"] = types.SimpleNamespace(
    dumps=json.dumps, loads=timed_loads
)
digest = hashlib.sha256()
size = chunks = 0
decode = hashing = 0.0
send(dict(type="etl_open", id=1, integration="fake", query_id="probe"))
while True:
    send(dict(type="etl_next", id=1))
    frame = recv()
    assert frame["id"] == 1
    if frame["type"] == "etl_end":
        assert frame["status"] == "eof"
        break
    assert frame["type"] == "etl_chunk"
    start = clock()
    data = base64.b64decode(frame["data_b64"])
    decode += clock() - start
    if chunks == 0:
        if sys.argv[2] == "short":
            data = data[1:]
        if sys.argv[2] == "flip":
            data = bytes([data[0] ^ 1]) + data[1:]
    start = clock()
    digest.update(data)
    hashing += clock() - start
    size += len(data)
    chunks += 1

receipt = dict(Bytes=size, Chunks=chunks, SHA=digest.hexdigest(),
               Decode=decode, Hash=hashing, Parse=parse)
send(dict(type="output", data=json.dumps(receipt)))
send(dict(type="exited", code=0))
