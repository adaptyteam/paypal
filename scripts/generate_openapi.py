#!/usr/bin/env python3
"""
Generate Go model packages from verbatim PayPal OpenAPI specifications.

Each PayPal API spec is generated into its own pure-type subpackage to avoid
cross-spec schema collisions. The original files under openapi/ are never
modified on disk; all preprocessing is performed in memory.

Usage:
    # Generate all packages defined in SPECS
    python3 scripts/generate_openapi.py

    # Generate a single package
    python3 scripts/generate_openapi.py --pkg orders

    # Print the preprocessed OpenAPI JSON for one package (debugging)
    python3 scripts/generate_openapi.py --patch-only orders

    # List manifest spec filenames (used by mask download)
    python3 scripts/generate_openapi.py --list-specs
"""
from __future__ import annotations

import argparse
import json
import os
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent

# Explicit manifest: (go_package_name, openapi_spec_filename)
SPECS: list[tuple[str, str]] = [
    ("orders", "checkout_orders_v2.json"),
    ("payments", "payments_payment_v2.json"),
    ("subscriptions", "billing_subscriptions_v1.json"),
    ("products", "catalogs_products_v1.json"),
    ("invoicing", "invoicing_v2.json"),
    ("payouts", "payments_payouts_batch_v1.json"),
    ("webhooks", "notifications_webhooks_v1.json"),
    ("webprofiles", "payment-experience_web_experience_profiles_v1.json"),
    ("transactions", "reporting_transactions_v1.json"),
    ("vault", "vault_payment_tokens_v3.json"),
]

# Deterministic within-spec x-go-name overrides for known PayPal naming collisions:
# - Mixin schemas (e.g. authorization_status) collide with inline enum types
#   derived from parent+field (e.g. Authorization.Status -> AuthorizationStatus).
# - Webhooks defines both PascalCase object wrappers (WebhookList) and snake_case
#   slice aliases (webhook_list) that normalize to the same Go identifier.
SCHEMA_NAME_OVERRIDES: dict[str, dict[str, str]] = {
    "orders": {
        "authorization_status": "AuthorizationStatusMixin",
        "capture_status": "CaptureStatusMixin",
        "refund_status": "RefundStatusMixin",
    },
    "payments": {
        "authorization_status": "AuthorizationStatusMixin",
        "capture_status": "CaptureStatusMixin",
        "refund_status": "RefundStatusMixin",
    },
    "subscriptions": {
        "subscription_status": "SubscriptionStatusMixin",
    },
    "webhooks": {
        "webhook_list": "WebhookItems",
        "event_list": "EventItems",
        "event_type_list": "EventTypeItems",
    },
}

# Preserve idiomatic Go struct field names when SCHEMA_NAME_OVERRIDES renames
# a referenced component schema (oapi-codegen otherwise propagates the schema's
# x-go-name to the parent struct field).
PROPERTY_NAME_OVERRIDES: dict[str, dict[tuple[str, str], str]] = {
    "webhooks": {
        ("WebhookList", "webhooks"): "Webhooks",
        ("EventList", "events"): "Events",
        ("EventTypeList", "event_types"): "EventTypes",
    },
}

# Remove stale `required` constraints where PayPal's OpenAPI spec disagrees with
# live server behavior: PayPal's Subscriptions v1 API accepts ApplicationContext
# without return_url/cancel_url (e.g. PayPal JS SDK popup flows setting only
# user_action=SUBSCRIBE_NOW), whereas serializing empty "" fails PayPal's
# uri/minLength validation with HTTP 400 INVALID_PARAMETER_SYNTAX.
OPTIONAL_FIELD_OVERRIDES: dict[str, dict[tuple[str, ...], tuple[str, ...]]] = {
    "subscriptions": {
        ("application_context",): ("return_url", "cancel_url"),
        ("subscription_revise_request", "application_context"): ("return_url", "cancel_url"),
    },
}

# Keys that carry only documentation/validation metadata and do not alter Go types.
META_KEYS = frozenset({
    "description",
    "title",
    "readOnly",
    "writeOnly",
    "deprecated",
    "example",
    "examples",
    "default",
    "not",
    "x-paypal-internal",
    "nullable",
})

NUMERIC_CONSTRAINT_KEYS = (
    "minLength",
    "maxLength",
    "minItems",
    "maxItems",
    "minimum",
    "maximum",
    "minProperties",
    "maxProperties",
)


def fix_spec_quirks(obj: object) -> None:
    """Fix PayPal OpenAPI 3.0 bugs in place for oapi-codegen compatibility."""
    if isinstance(obj, dict):
        # String-typed numeric constraints (e.g. minLength: "1" in invoicing_v2)
        for key in NUMERIC_CONSTRAINT_KEYS:
            val = obj.get(key)
            if isinstance(val, str):
                obj[key] = float(val) if "." in val else int(val)

        # OpenAPI 3.1 type arrays in 3.0 documents (e.g. patch.value).
        # Only set nullable when collapsing to a single concrete type; untyped
        # `any` already accepts nil/JSON null while keeping `,omitempty` so
        # JSON Patch `remove` ops do not emit `"value":null`.
        typ = obj.get("type")
        if isinstance(typ, list):
            non_null = [t for t in typ if t != "null"]
            if len(non_null) == 1:
                obj["type"] = non_null[0]
                if "null" in typ:
                    obj["nullable"] = True
            else:
                obj.pop("type")

        for v in obj.values():
            fix_spec_quirks(v)
    elif isinstance(obj, list):
        for item in obj:
            fix_spec_quirks(item)


def strip_inline_enum_titles(obj: object, *, is_top_level: bool = False) -> None:
    """Remove title from inline enum properties to avoid spurious type name collisions."""
    if isinstance(obj, dict):
        if not is_top_level and "enum" in obj and "title" in obj:
            del obj["title"]
        for v in obj.values():
            strip_inline_enum_titles(v, is_top_level=False)
    elif isinstance(obj, list):
        for item in obj:
            strip_inline_enum_titles(item, is_top_level=False)


def unwrap_metadata_allof(obj: object) -> object:
    """
    Replace single-$ref metadata-only allOf wrappers with direct $ref.

    PayPal's OpenAPI 3.0 specs wrap 400+ $ref fields in:
        {"allOf": [{"$ref": "#/components/schemas/foo"}, {"description": "..."}]}
    which causes oapi-codegen to flatten them into anonymous inline structs
    instead of reusing the named Go type. We unwrap only when no structural
    keywords (properties, required, enum, items, type, additionalProperties)
    are present on the wrapper or sibling members.
    """
    if isinstance(obj, dict):
        for k in list(obj.keys()):
            obj[k] = unwrap_metadata_allof(obj[k])

        all_of = obj.get("allOf")
        if isinstance(all_of, list):
            refs = [
                item for item in all_of
                if isinstance(item, dict) and "$ref" in item and len(item) == 1
            ]
            others = [
                item for item in all_of
                if not (isinstance(item, dict) and "$ref" in item and len(item) == 1)
            ]
            if (
                len(refs) == 1
                and all(
                    isinstance(item, dict) and set(item.keys()).issubset(META_KEYS)
                    for item in others
                )
            ):
                outer_structural = set(obj.keys()) - {"allOf"} - META_KEYS
                if not outer_structural:
                    return {"$ref": refs[0]["$ref"]}
        return obj

    if isinstance(obj, list):
        return [unwrap_metadata_allof(item) for item in obj]

    return obj


def _is_header_param(param: object, comp_params: dict[str, dict]) -> bool:
    if not isinstance(param, dict):
        return False
    if "$ref" in param:
        ref = param["$ref"]
        if isinstance(ref, str) and ref.startswith("#/components/parameters/"):
            param = comp_params.get(ref.split("/")[-1], {})
    return isinstance(param, dict) and param.get("in") == "header"


def preprocess_spec(pkg: str, spec: dict) -> dict:
    """Apply all deterministic transforms to a loaded OpenAPI spec dict."""
    fix_spec_quirks(spec)

    components = spec.get("components", {})
    comp_params = components.get("parameters", {})

    # Keep paths (2xx responses + query/path parameters) so oapi-codegen
    # natively prunes all 4xx/5xx error schemas and generates query-only *Params.
    for path_item in spec.get("paths", {}).values():
        if not isinstance(path_item, dict):
            continue
        if "parameters" in path_item and isinstance(path_item["parameters"], list):
            path_item["parameters"] = [
                p for p in path_item["parameters"]
                if not _is_header_param(p, comp_params)
            ]
        for method in ("get", "post", "put", "patch", "delete", "options", "head"):
            op = path_item.get(method)
            if not isinstance(op, dict):
                continue
            op.pop("callbacks", None)
            if "parameters" in op and isinstance(op["parameters"], list):
                op["parameters"] = [
                    p for p in op["parameters"]
                    if not _is_header_param(p, comp_params)
                ]
            if "responses" in op and isinstance(op["responses"], dict):
                op["responses"] = {
                    code: resp
                    for code, resp in op["responses"].items()
                    if str(code).startswith("2")
                }

    # Prune callbacks, header parameters, and non-2xx reusable responses
    components.pop("callbacks", None)
    if "parameters" in components and isinstance(components["parameters"], dict):
        components["parameters"] = {
            name: param
            for name, param in components["parameters"].items()
            if not (isinstance(param, dict) and param.get("in") == "header")
        }
    if "responses" in components and isinstance(components["responses"], dict):
        components["responses"] = {
            name: resp
            for name, resp in components["responses"].items()
            if str(name).startswith("2")
        }

    schemas = components.get("schemas", {})
    for schema in schemas.values():
        strip_inline_enum_titles(schema, is_top_level=True)

    components["schemas"] = unwrap_metadata_allof(schemas)
    spec["paths"] = unwrap_metadata_allof(spec.get("paths", {}))

    # Apply deterministic within-spec collision overrides
    for schema_name, go_name in SCHEMA_NAME_OVERRIDES.get(pkg, {}).items():
        if schema_name in components["schemas"]:
            components["schemas"][schema_name]["x-go-name"] = go_name

    # Preserve idiomatic field names on wrapper structs whose property $refs a renamed schema
    for (schema_name, prop_name), go_name in PROPERTY_NAME_OVERRIDES.get(pkg, {}).items():
        target_schema = components["schemas"].get(schema_name)
        if isinstance(target_schema, dict):
            prop = target_schema.get("properties", {}).get(prop_name)
            if isinstance(prop, dict):
                prop["x-go-name"] = go_name

    # Drop stale required constraints that contradict PayPal's live API behavior
    for path_keys, opt_fields in OPTIONAL_FIELD_OVERRIDES.get(pkg, {}).items():
        node = components["schemas"].get(path_keys[0])
        for prop_key in path_keys[1:]:
            if isinstance(node, dict):
                node = node.get("properties", {}).get(prop_key)
        if isinstance(node, dict) and isinstance(node.get("required"), list):
            remaining = [f for f in node["required"] if f not in opt_fields]
            if remaining:
                node["required"] = remaining
            else:
                node.pop("required", None)

    # Skip redundant optional pointers on named container schemas (slice/map aliases).
    # oapi-codegen's prefer-skip-optional-pointer-on-container-types only inspects
    # inline container properties, leaving $ref array/map schemas as *FooList/*Map.
    for schema in components["schemas"].values():
        if not isinstance(schema, dict):
            continue
        is_array = schema.get("type") == "array"
        is_freeform_map = (
            schema.get("type") == "object"
            and not schema.get("properties")
            and not schema.get("allOf")
            and not schema.get("oneOf")
            and not schema.get("anyOf")
        )
        if is_array or is_freeform_map:
            schema["x-go-type-skip-optional-pointer"] = True

    return spec


EXPECTED_OAPI_CODEGEN_VERSION = "v2.9.0"


def verify_codegen_version(cmd: list[str]) -> None:
    """Verify the oapi-codegen binary matches the version pinned in tools.mod."""
    if os.environ.get("SKIP_VERSION_CHECK") == "1":
        return
    res = subprocess.run([*cmd, "-version"], cwd=ROOT, capture_output=True, text=True)
    output = (res.stdout + "\n" + res.stderr).strip()
    if res.returncode != 0 or EXPECTED_OAPI_CODEGEN_VERSION not in output:
        raise RuntimeError(
            f"oapi-codegen version mismatch for {' '.join(cmd)}: "
            f"expected {EXPECTED_OAPI_CODEGEN_VERSION}, got:\n{output}\n"
            f"(set SKIP_VERSION_CHECK=1 to override)"
        )


def resolve_codegen_cmd() -> list[str]:
    """Use pinned go tool (tools.mod) when available, otherwise PATH oapi-codegen."""
    if os.environ.get("OAPI_CODEGEN"):
        cmd = [os.environ["OAPI_CODEGEN"]]
        verify_codegen_version(cmd)
        return cmd
    tools_mod = ROOT / "tools.mod"
    tools_sum = ROOT / "tools.sum"
    if tools_mod.exists() and tools_sum.exists():
        return ["go", "tool", "-modfile=tools.mod", "oapi-codegen"]
    binary = shutil.which("oapi-codegen")
    if binary:
        cmd = [binary]
        verify_codegen_version(cmd)
        return cmd
    raise RuntimeError(
        "oapi-codegen not found (neither tools.mod+tools.sum nor PATH oapi-codegen)"
    )


def generate_package(pkg: str, spec_filename: str, codegen_cmd: list[str]) -> int:
    spec_path = ROOT / "openapi" / spec_filename
    if not spec_path.exists():
        raise FileNotFoundError(f"OpenAPI spec not found: {spec_path}")

    with spec_path.open() as f:
        spec = json.load(f)

    patched = preprocess_spec(pkg, spec)

    out_dir = ROOT / pkg
    out_dir.mkdir(parents=True, exist_ok=True)
    out_file = out_dir / "types_gen.go"

    with tempfile.TemporaryDirectory(prefix=f"paypal_oapi_{pkg}_") as tmpdir:
        tmp = Path(tmpdir)
        patched_path = tmp / f"{pkg}.json"
        cfg_path = tmp / f"{pkg}.yaml"

        with patched_path.open("w") as f:
            json.dump(patched, f, indent=2)

        cfg_path.write_text(
            f"package: {pkg}\n"
            "generate:\n"
            "  models: true\n"
            "compatibility:\n"
            "  always-prefix-enum-values: true\n"
            "output-options:\n"
            "  skip-enum-validate: true\n"
            "  prefer-skip-optional-pointer-on-container-types: true\n"
            "  generate-types-for-anonymous-schemas: true\n"
            "  resolve-type-name-collisions: true\n"
            "  name-normalizer: ToCamelCaseWithInitialisms\n"
            "  type-mapping:\n"
            "    string:\n"
            "      formats:\n"
            "        date-time:\n"
            "          type: string\n"
            f"output: {out_file}\n"
        )

        result = subprocess.run(
            [*codegen_cmd, "-config", str(cfg_path), str(patched_path)],
            cwd=ROOT,
            capture_output=True,
            text=True,
        )
        if result.returncode != 0:
            raise RuntimeError(
                f"oapi-codegen failed for {pkg} ({spec_filename}):\n{result.stderr}"
            )

    lines = len(out_file.read_text().splitlines())
    print(f"  {pkg:15s} <- {spec_filename:52s} ({lines:5d} lines)", file=sys.stderr)
    return lines


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--pkg",
        help="Generate only the named package (e.g. orders)",
    )
    parser.add_argument(
        "--patch-only",
        metavar="PKG",
        help="Write preprocessed OpenAPI JSON for PKG to stdout without running oapi-codegen",
    )
    parser.add_argument(
        "--list-specs",
        action="store_true",
        help="Print manifest OpenAPI spec filenames (one per line)",
    )
    args = parser.parse_args()

    if args.list_specs:
        for _, filename in SPECS:
            print(filename)
        return 0

    spec_map = dict(SPECS)

    if args.patch_only:
        pkg = args.patch_only
        if pkg not in spec_map:
            print(f"Unknown package: {pkg}. Valid: {', '.join(spec_map)}", file=sys.stderr)
            return 1
        with (ROOT / "openapi" / spec_map[pkg]).open() as f:
            patched = preprocess_spec(pkg, json.load(f))
        json.dump(patched, sys.stdout, indent=2)
        sys.stdout.write("\n")
        return 0

    if args.pkg and args.pkg not in spec_map:
        print(f"Unknown package: {args.pkg}. Valid: {', '.join(spec_map)}", file=sys.stderr)
        return 1
    targets = [(args.pkg, spec_map[args.pkg])] if args.pkg else SPECS

    codegen_cmd = resolve_codegen_cmd()
    print(f"Using generator: {' '.join(codegen_cmd)}", file=sys.stderr)

    total = 0
    for pkg, filename in targets:
        total += generate_package(pkg, filename, codegen_cmd)

    print(f"Generated {len(targets)} packages ({total} total lines)", file=sys.stderr)
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except Exception as exc:
        print(f"error: {exc}", file=sys.stderr)
        sys.exit(1)
