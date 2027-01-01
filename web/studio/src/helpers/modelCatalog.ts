export const modelCategories = ['chat', 'image', 'video', 'audio', 'retrieval', 'other', 'unknown'] as const;
export type ModelCategory = typeof modelCategories[number];
export const modelCapabilities = ['vision', 'documents', 'tools', 'streaming', 'reasoning', 'structured_output', 'audio_input', 'video_input', 'chat', 'image_generation', 'video_generation', 'speech', 'transcription', 'translation'] as const;
export type ModelCapability = typeof modelCapabilities[number];

export interface CatalogModel {
  name: string;
  display_name?: string;
  description?: string;
  aliases?: string[];
  category: ModelCategory;
  capabilities?: Partial<Record<ModelCapability, boolean>>;
  metadata_configured?: boolean;
  recommended?: boolean;
  usable: boolean;
  groups: string[];
  context_tokens?: number;
  max_output_tokens?: number;
  pricing_status?: 'unknown' | 'restricted' | 'token' | 'operation' | 'variable';
  price?: { input: number; output: number; cache_read?: number; cache_write?: number; cache_write_1h?: number };
}

export type ModelCatalog = { group: string; models: CatalogModel[] };

export function matchModel(model: CatalogModel, query: string) {
  const search = query.trim().toLowerCase();
  return [model.name, model.display_name, ...(model.aliases || []), model.description]
    .some((value) => value?.toLowerCase().includes(search));
}

export function modelMatchesPurpose(model: CatalogModel, purpose?: Exclude<ModelCategory, 'unknown' | 'other'>, requiredCapability?: ModelCapability) {
  const cap = requiredCapability || (purpose === 'chat' ? 'chat' : purpose === 'image' ? 'image_generation' : purpose === 'video' ? 'video_generation' : undefined);
  if (cap && model.capabilities?.[cap] !== undefined) return model.capabilities[cap] === true;
  return !purpose || model.category === purpose || model.category === 'unknown';
}

// Keep endpoint availability authoritative and preserve old selections when the
// metadata service is unavailable. On a successful catalog fetch, remove stale
// IDs and known incompatible models, with explicitly recommended models first.
export function filterModelIds(ids: string[], catalog: ModelCatalog | null | undefined, purpose?: Exclude<ModelCategory, 'unknown' | 'other'>, requiredCapability?: ModelCapability): string[] {
  const unique = [...new Set(ids)];
  if (!catalog) return unique;
  const byId = new Map(catalog.models.map((model) => [model.name, model]));
  return unique.filter((id) => {
    const model = byId.get(id);
    return !!model?.usable && modelMatchesPurpose(model, purpose, requiredCapability);
  }).sort((a, b) => Number(!!byId.get(b)?.recommended) - Number(!!byId.get(a)?.recommended));
}
