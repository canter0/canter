import type { Account, AccountProfile } from "./canter-api";

export const emptyProfile: AccountProfile = { nickname: "", username: "", bio: "", status: "", presence: "online", avatarVersion: "" };
export const presenceLabels: Record<AccountProfile["presence"], string> = { online: "Online", away: "Away", dnd: "Do Not Disturb", invisible: "Invisible" };

export function profileName(account: Account) {
  return account.profile?.nickname || account.profile?.username || account.email.split("@")[0] || "Your profile";
}

export function profileAvatarURL(profile?: AccountProfile) {
  return profile?.avatarVersion ? `/api/canter/me/profile/avatar?v=${encodeURIComponent(profile.avatarVersion)}` : undefined;
}

export async function prepareProfilePhoto(file: File): Promise<string> {
  if (!["image/png", "image/jpeg", "image/webp"].includes(file.type)) throw new Error("Choose a PNG, JPEG or WebP photo.");
  if (file.size > 10 * 1024 * 1024) throw new Error("Choose a photo under 10 MB.");
  const bitmap = await createImageBitmap(file);
  try {
    if (bitmap.width * bitmap.height > 25_000_000) throw new Error("Choose a photo under 25 megapixels.");
    const canvas = document.createElement("canvas");
    canvas.width = canvas.height = 256;
    const context = canvas.getContext("2d");
    if (!context) throw new Error("Your browser could not prepare this photo.");
    const side = Math.min(bitmap.width, bitmap.height);
    context.drawImage(bitmap, (bitmap.width - side) / 2, (bitmap.height - side) / 2, side, side, 0, 0, 256, 256);
    return canvas.toDataURL("image/png").split(",", 2)[1];
  } finally { bitmap.close(); }
}
