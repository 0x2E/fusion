import { APIError } from "@/lib/api";

const GROUP_NAME_CONFLICT = "group name already exists";
const FEED_LINK_CONFLICT = "feed link already exists";

function isBadRequestWithMessage(error: unknown, message: string): boolean {
  return (
    error instanceof APIError &&
    error.status === 400 &&
    error.message === message
  );
}

export function isGroupNameConflict(error: unknown): boolean {
  return isBadRequestWithMessage(error, GROUP_NAME_CONFLICT);
}

export function isFeedLinkConflict(error: unknown): boolean {
  return isBadRequestWithMessage(error, FEED_LINK_CONFLICT);
}
