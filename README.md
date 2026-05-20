# How the Heck (`hth`)

**How the Heck** is a high-performance, open-source, multi-agent AI command suggestion and execution system. 

If you aren't sure how to perform a task—such as checking the amount of disk space Docker is using in megabytes and without color codes—you can ask **How the Heck**, and it will determine the correct command, execute it, and return the clean output for you.

---

## Features

- **Multi-Agent Orchestration:** Decomposes complex terminal instructions into clear, safe execution steps.
- **Interactive Verification:** Explains the commands it suggests and asks for permission before execution.
- **Fast Startup:** Built with Go for near-zero execution overhead.

## Installation

1. **Clone the repository:**
   ```bash
   git clone https://github.com/nick-valentine/how-the-heck.git
   cd how-the-heck
   ```

2. **Build and install:**
   ```bash
   make install
   ```

3. **Configure your PATH:**
   Ensure the installation destination for the `hth` binary is in your system's `PATH`.

4. **Initialize the agents:**
   Initialize the local database and setup configuration:
   ```bash
   hth --init
   ```

5. **Set up your LLM Provider:**
   Configure your preferred model provider by setting the appropriate API key environment variable (e.g., `OPENAI_API_KEY`).

## Usage

Run `hth` followed by your command query in plain English:

```bash
hth "get the docker system df in mb and without colors"
```

---

*Written in Go and powered by [langchain-go](https://github.com/langchain-ai/langchain-go).*
