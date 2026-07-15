# Wormhole v2

Transfer large files through Docker registries with robust resumability.

---

## Quick Start

**The safe way to transfer large files (prevents SSH timeout issues):**

```bash
# 1. Start a tmux session (so transfers survive SSH disconnects)
tmux new -s wormhole-transfer

# 2. Run your transfer
wormhole push myfile.tar --repo myrepo --tag v1

# 3. Detach from tmux anytime: Ctrl+B, then D

# 4. Reattach later to check progress
tmux attach -t wormhole-transfer

# 5. After transfer completes, exit tmux
exit
```

**Check progress from any terminal (even after SSH reconnect):**

```bash
wormhole status myfile.tar_chunks/manifest.json
```

---

## Installation

```bash
cd wormhole-v2
make deps     # Download dependencies
make build    # Build binary
sudo cp build/wormhole /usr/local/bin/
```

---

## Commands

### `wormhole push`

Push a file to the registry.

```bash
wormhole push <file> --repo <name> [options]
```

| Flag | Short | Default | Description |
|------|-------|---------|-------------|
| `--repo` | `-r` | *required* | Repository name |
| `--tag` | `-t` | `latest` | Image tag |
| `--chunk-size` | `-c` | `100` | Chunk size in MB |
| `--parallel` | `-p` | `3` | Concurrent uploads |
| `--retry` | `-m` | `10` | Max retries per layer |
| `--registry` | | `gitlab-registry.gs.mil/...` | Registry URL |
| `--compress` | | `false` | Gzip chunks before upload |
| `--skip-tmux-check` | | `false` | Skip tmux warning |

**Examples:**

```bash
# Basic push
wormhole push backup.tar --repo backups --tag jan2026

# Large file on unstable network (smaller chunks = less data lost on retry)
wormhole push huge-file.tar --repo data --tag v1 --chunk-size 50 --retry 20

# Fast network (larger chunks = fewer layers)
wormhole push file.tar --repo data --tag v1 --chunk-size 200 --parallel 5
```

**Tips:**
- Use `--chunk-size 50` on unstable networks (less data to re-upload on failure)
- Use `--chunk-size 150-200` on stable networks (faster overall)
- Increase `--retry` for very large files or flaky connections

---

### `wormhole resume`

Resume an interrupted transfer.

```bash
wormhole resume [manifest-file] [options]
```

| Flag | Short | Default | Description |
|------|-------|---------|-------------|
| `--retry` | `-m` | `10` | Max retries per layer |
| `--parallel` | `-p` | `3` | Concurrent uploads |

**Examples:**

```bash
# Resume (auto-finds manifest in current directory)
wormhole resume

# Resume specific transfer
wormhole resume myfile.tar_chunks/manifest.json

# Resume with more retries
wormhole resume myfile.tar_chunks/manifest.json --retry 20
```

---

### `wormhole status`

Check transfer progress (works from any terminal).

```bash
wormhole status <manifest-file>
```

**Example:**

```bash
wormhole status myfile.tar_chunks/manifest.json
```

**Output:**

```
Wormhole Transfer Status
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

File:    myfile.tar (20.5 GB)
Target:  gitlab-registry.gs.mil/.../myrepo:v1
Started: 2026-01-26 14:30:00 (2h 15m ago)

Progress: ████████████████░░░░░░░░░░░░░░ 156/205 layers (76%)

Layer Status:
  ✓ Uploaded:    156 layers
  ⟳ In Progress: 3 layers
  ○ Pending:     46 layers
  ✗ Failed:      0 layers
```

**Tip:** Use this after SSH reconnects to see where you're at without disrupting the transfer.

---

### `wormhole verify`

Verify an image exists on the registry.

```bash
wormhole verify <image>
```

**Example:**

```bash
wormhole verify gitlab-registry.gs.mil/scaleai/scaleai-cicd/myrepo:v1
```

---

### `wormhole pull` (DOES NOT WORK UNLESS BINARY IS ALSO IN HIGHSIDE) SKIP TO REASSEMBLY

Pull and extract a file from the registry.

```bash
wormhole pull <image> --output <file>
```

| Flag | Short | Default | Description |
|------|-------|---------|-------------|
| `--output` | `-o` | *required* | Output file path |

**Example:**

```bash
wormhole pull gitlab-registry.gs.mil/scaleai/scaleai-cicd/myrepo:v1 --output restored.tar
```

### `wormhole reassembly process`
The contents are stored as `chunks` in the root directory and will need to be reassembed. 

```bash
# run the container and export files
docker create --name test <url-of-image>
docker create --name test <url-of-image> sh -c 'exit 0' #SIPR ONLY

cd <directoryYouWantFiles>
docker cp test:/. .
docker rm -f test
cat chunk* > output.tar

# untar contents, you will be left with multiple chunk-* files and reassemble
tar -xvf output.tar
rm -rf chunk* 
```


---

## Troubleshooting

**Transfer keeps failing?**
- Use smaller chunks: `--chunk-size 50`
- Increase retries: `--retry 20`
- Check network connectivity to registry

**SSH disconnected mid-transfer?**
1. SSH back in
2. Check status: `wormhole status <manifest-file>`
3. Reattach to tmux: `tmux attach -t wormhole-transfer`

**Want to cancel a transfer?**
- Press `Ctrl+C` - progress is saved automatically
- Resume later with `wormhole resume`

---

## File Structure After Push

```
myfile.tar_chunks/
├── chunk_001.part
├── chunk_002.part
├── ...
├── manifest.json        # Transfer state (tracks progress)
└── .wormhole-session    # Session info (tmux reattach commands)
```

Keep `manifest.json` until transfer completes - it's needed for resume.
