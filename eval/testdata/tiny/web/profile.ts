export type Profile = { name: string };

export function renderProfile(profile: Profile): string {
  return `<h1>${profile.name}</h1>`;
}
