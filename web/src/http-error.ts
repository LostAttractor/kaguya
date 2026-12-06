export async function readErrorDetail(response: Response): Promise<string> {
  const text = (await response.text()).trim();
  if (!text) return "";
  if (response.headers.get("Content-Type")?.toLowerCase().startsWith("application/json")) {
    try {
      const parsed = JSON.parse(text) as { error?: unknown } | null;
      if (parsed && typeof parsed.error === "string" && parsed.error.trim()) return parsed.error.trim();
    } catch {
      // Fall back to raw text when an error response has truncated or malformed JSON.
    }
  }
  return text;
}
