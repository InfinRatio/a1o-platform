# Model capability registry

Open **Admin → Settings → Model metadata** as the root operator. Select an enabled public model ID (or enter a future model ID), configure its display name, description, aliases, category, context and maximum output token limit, and select Supported/Not supported/Unknown for each declared capability. Apply the edit to the draft registry and then Save registry.

The metadata never makes a model accessible, changes an upstream mapping, or changes the price book. It is descriptive, not an access-control mechanism. Group availability comes from enabled ability rows with active channels and active subscription accounts. Temporary service failures or provider-side restrictions are not represented by availability; actual requests still use the gateway's routing and validation.

- Undeclared models and capability fields are **unknown**, never inferred from names. Use explicit generation capabilities for models supporting more than one category. Aliases are search-only labels; send the exact public ID to the API.
- Metadata values take priority over legacy `MODEL_CONTEXT_LIMITS`; neither limits nor declarations are guarantees that upstreams support a parameter.
- Token rates are calculated for the caller's billing group using the actually mapped upstream model IDs. If eligible channels disagree or any lacks rates, the catalog does not promise a single price. Media operation charges depend on endpoint, model, input and generation parameters.
- A root-only `ModelMetadata` setting stores a JSON object keyed by public model ID. It can be managed through the existing option API. Example:

```json
{
  "site-chat": {
    "display_name": "Site Chat",
    "aliases": ["writing", "assistant"],
    "category": "chat",
    "context_tokens": 64000,
    "max_output_tokens": 4096,
    "recommended": true,
    "capabilities": {"chat": true, "vision": true, "tools": false}
  }
}
```

Only declare verified values. Leave unknown capabilities absent, rather than setting them false. Deleting the metadata does not remove a model or channel. No provider credentials belong in the registry.
