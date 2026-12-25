import { expect } from "@playwright/test";
import type { APIRequestContext } from "@playwright/test";

import { mailpitUrl } from "./environment";

/** The pages that emails link to. */
type LinkedPath = "/reset-password" | "/verify-email";

// The worker sends mail in the background, about once a second.
const DELIVERY_TIMEOUT_MS = 15_000;

type SearchResult = { messages: { ID: string }[] };
type Message = { Text: string };

/** The text of every email to `address`, newest first. */
export async function readMailTo(request: APIRequestContext, address: string): Promise<string[]> {
  const search = await request.get(`${mailpitUrl}/api/v1/search`, {
    params: { query: `to:"${address}"` },
  });
  expect(search.ok()).toBe(true);
  const { messages }: SearchResult = await search.json();

  return Promise.all(
    messages.map(async ({ ID }) => {
      const response = await request.get(`${mailpitUrl}/api/v1/message/${ID}`);
      const message: Message = await response.json();
      return message.Text;
    }),
  );
}

/**
 * Waits for an email to `address` that links to `path`, and returns the newest link as it was sent.
 * After asking for another email, pass the link from the earlier one to wait for its replacement.
 */
export async function waitForMailedLink(
  request: APIRequestContext,
  address: string,
  path: LinkedPath,
  previousLink?: string,
): Promise<string> {
  let link: string | undefined;
  await expect
    .poll(
      async () => {
        const links = (await readMailTo(request, address)).flatMap(
          (text) => text.match(/http\S+/g) ?? [],
        );
        link = links.find(
          (candidate) => candidate.includes(`${path}?token=`) && candidate !== previousLink,
        );
        return link;
      },
      { message: `an email to ${address} that links to ${path}`, timeout: DELIVERY_TIMEOUT_MS },
    )
    .toBeDefined();

  return link ?? "";
}
