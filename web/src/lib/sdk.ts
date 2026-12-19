// The Python SDK snippets the empty pages show by default; plain
// OpenTelemetry and the HTTP API are in the docs.

export const SDK_INSTALL = 'pip install "symod[langchain]"';

export const DOCS = "https://github.com/dyeto/symod";

/** symod.register(...) for this server, with the key line when auth is on. */
export function sdkRegister(origin: string, authOn: boolean): string {
  return `import symod

symod.register(
    base_url="${origin}",${authOn ? `
    api_key="<your API key>",` : ""}
    project="my-agent",
)`;
}
