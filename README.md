# Quorum Chamber

How do three computers agree on something when messages get lost and any of them can crash? It's how a bank's records survive a dead server.

Start with **[Pizza or tacos?](dinner/)** Three friends pick dinner by text, and five rules keep them from ending up with two dinners. Break a rule and the page tries every evening that could possibly happen, then draws the one that goes wrong as a comic.

![Breaking a rule and seeing the evening that ends with two dinners](docs/images/dinner.webp)

Download [`dinner/index.html`](dinner/index.html) and open it. There's nothing to install.

With all five rules on, there are 74,681 different situations the friends can get into, and none of them has two dinners. Break any single rule and it finds the shortest way it goes wrong, in 8 to 13 steps. The friends are following Paxos, a well-known method for getting computers to agree.

## The same thing with real programs

The rest of this repo is that idea for real: three separate programs on your computer keeping one set of records, using HashiCorp's Raft library. You can cut one off, shut one down, or lose an answer on purpose, and watch what happens to the records.

![Three programs that all wrote down the same changes](docs/images/calm.jpg)

![One of them cut off from the other two](docs/images/cut.jpg)

Things to try:

- **Cut off the leader.** The other two pick a new one and carry on. The one that's cut off can't change anything on its own.
- **Lose the answer on purpose.** The change goes through but you never hear back. Send the same request again and you get the first answer, and it doesn't happen twice.
- **Shut one down, make changes, start it again.** It catches up by itself.

## Run the real one

Go 1.27.4 and Python 3.10+ are required; Node 22+ runs the frontend and retained-model tests. No cloud service, Docker or credentials are needed.

```sh
go mod download
go build -o .runtime/chamber ./cmd/chamber
./.runtime/chamber serve --workspace .runtime/demo --port 8905
```

On Windows, build `.runtime/chamber.exe` and invoke that path. Open **http://127.0.0.1:8905**. The controller starts three owned children and six directed TCP proxies on separately allocated loopback ports. Their addresses are saved in `cluster.json`; if a port is taken, it stops instead of touching the other program.

In another terminal, populate an **empty** lab with made-up records:

```sh
python scripts/seed_demo.py --url http://127.0.0.1:8905
```

It includes a few that clash and one whose answer is lost on purpose.

## How it's checked

- The dinner rules are written twice, once in JavaScript and once in Python. Both find exactly the same 74,681 situations.
- Each broken rule's comic is replayed step by step to make sure every step is allowed.
- For the real programs, a script kills them, cuts connections and loses answers, then a separate Python program goes through all the records and checks that nothing was lost, repeated or out of order. This runs on Linux and Windows on every push.

```sh
go test ./...
npm test
python -m unittest discover -s tests
python scripts/validate.py --output .runtime/study.json
python scripts/verify.py --report .runtime/study.json --output .runtime/result.json
```

<details>
<summary>Good to know</summary>

- The dinner page covers three friends, two callers and three rounds. That's enough to show why each rule matters, but it isn't a proof for bigger groups.
- Staying safe isn't the same as finishing. With bad luck, the friends can go all night without picking anything.
- Raft itself comes from HashiCorp. What's here is the records, the retry handling, the connection cutting, the page and the checks.
- The real one runs on one computer only. It has no passwords or encryption, and it hasn't been tested with the power cut.
- It holds up to 2,048 changes and 128 records.
- The records are made up.

</details>

More: [how it's built](docs/ARCHITECTURE.md), [running it](docs/RUNBOOK.md), [what was tested](docs/VALIDATION.md), [libraries and licences](docs/PROVENANCE.md). An older [Paxos simulator](legacy/README.md) is kept in `legacy/`.
