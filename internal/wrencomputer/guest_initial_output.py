# Embedded only in the sandbox helper. An absent log is not an empty stream.
def read_initial_file(path, limit):
    fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    with os.fdopen(fd, "rb") as source:
        info = os.fstat(fd)
        if not stat_is_regular(info.st_mode) or info.st_size > limit:
            raise ValueError("Not a short job result")
        raw = source.read(limit + 1)
        if len(raw) != info.st_size:
            raise ValueError("Job result changed")
        return raw


def with_initial_output(identifier, job):
    # The worker atomically publishes terminal state after closing both logs.
    # Do not wait for long commands or turn an optional read into a failed POST.
    deadline = time.monotonic() + 0.120
    try:
        path = job_path(identifier)
        state = job
        while state.get("status") in ("starting", "running"):
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                return job
            time.sleep(min(0.005, remaining))
            state = json.loads(read_initial_file(path / "state.json", 4096))
        if (state.get("id") != identifier or state.get("status") not in ("completed", "failed")
                or type(state.get("exitCode")) is not int or state.get("outputTruncated") or state.get("logTruncated")):
            return job
        chunks = []
        for stream in ("stdout", "stderr"):
            raw = read_initial_file(path / (stream + ".log"), 16384)
            chunks.append({"jobId": identifier, "stream": stream, "status": state["status"],
                           "exitCode": state["exitCode"], "offset": 0, "nextOffset": len(raw),
                           "dataBase64": base64.b64encode(raw).decode(), "eof": True, "logTruncated": False})
        return {**job, "status": state["status"], "exitCode": state["exitCode"],
                "updatedAt": state["updatedAt"], "initialOutput": chunks}
    except (OSError, ValueError, KeyError, TypeError, AttributeError, RecursionError):
        return job
