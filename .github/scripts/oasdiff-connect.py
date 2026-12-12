#!/usr/bin/env python3
"""Compare CONNECT operations omitted by the OpenAPI 3.0.3 method list."""

from argparse import ArgumentParser
import json
from pathlib import Path
from urllib.parse import unquote


EXTENSION = "x-oai-additionalOperations"
STANDARD_METHODS = ("get", "head", "post", "put", "patch", "delete", "options", "trace")


def resolve_local(document, pointer):
    if not isinstance(pointer, str) or not pointer.startswith("#/"):
        raise ValueError(f"expected a local OpenAPI reference, got {pointer!r}")
    current = document
    try:
        for part in unquote(pointer[2:]).split("/"):
            key = part.replace("~1", "/").replace("~0", "~")
            current = current[int(key)] if isinstance(current, list) and key.isdecimal() else current[key]
    except (KeyError, IndexError, TypeError) as error:
        raise ValueError(f"OpenAPI reference not found: {pointer}") from error
    return current


def referenced_values(document, value, references):
    if isinstance(value, dict):
        if "$ref" in value:
            pointer = value["$ref"]
            target = resolve_local(document, pointer)
            if pointer not in references:
                references[pointer] = target
                referenced_values(document, target, references)
        for child in value.values():
            referenced_values(document, child, references)
    elif isinstance(value, list):
        for child in value:
            referenced_values(document, child, references)


def wire_values(value):
    if isinstance(value, dict):
        return {
            key: item if key in ("default", "enum") else wire_values(item)
            for key, item in value.items()
            if key not in ("description", "summary") or not isinstance(item, str)
        }
    if isinstance(value, list):
        return [wire_values(item) for item in value]
    return value


def connect_contract(document, item, operation):
    security = operation.get("security", document.get("security", []))
    schemes = document.get("components", {}).get("securitySchemes", {})
    used_schemes = {}
    for requirement in security:
        for name in requirement:
            if name not in schemes:
                raise ValueError(f"security scheme {name!r} is missing")
            used_schemes[name] = schemes[name]
    contract = {
        "operation": operation,
        "inheritedParameters": item.get("parameters", []),
        "servers": operation.get("servers") or item.get("servers") or document.get("servers") or [{"url": "/"}],
        "security": security,
        "securitySchemes": used_schemes,
    }
    references = {}
    referenced_values(document, contract, references)
    return wire_values(contract), wire_values(references)


def read_connect(document):
    paths = document.get("paths", {})
    operation_ids = {
        item[method].get("operationId")
        for item in paths.values()
        for method in STANDARD_METHODS
        if method in item
    }
    contracts, projected_paths = {}, {}
    for path, item in sorted(paths.items()):
        try:
            if any(key.upper() == "CONNECT" for key in item):
                raise ValueError(f"register CONNECT in {EXTENSION}")
            if EXTENSION not in item:
                continue
            extra = item[EXTENSION]
            if not isinstance(extra, dict) or set(extra) != {"CONNECT"} or not isinstance(extra["CONNECT"], dict):
                raise ValueError(f"{EXTENSION} must contain a CONNECT operation object")
            operation = extra["CONNECT"]
            operation_id = operation.get("operationId")
            if not isinstance(operation_id, str) or not operation_id.strip() or operation_id in operation_ids:
                raise ValueError("CONNECT needs a unique operationId")
            operation_ids.add(operation_id)
            if not isinstance(operation.get("responses"), dict) or not operation["responses"]:
                raise ValueError("CONNECT needs a nonempty responses object")
            contracts[path] = connect_contract(document, item, operation)
            # Only the validation document uses a fixed method. Keep the original path and fields it inherits.
            projected = {field: item[field] for field in ("servers", "parameters") if field in item}
            projected_paths[path] = {**projected, "post": operation}
        except (AttributeError, TypeError, ValueError) as error:
            raise ValueError(f"{path}: {error}") from error
    return contracts, projected_paths


def main():
    parser = ArgumentParser(description=__doc__)
    parser.add_argument("base", type=Path)
    parser.add_argument("candidate", type=Path)
    parser.add_argument("validation_spec", type=Path)
    parser.add_argument(
        "--allow-removal",
        action="store_true",
        help="allow removing a whole CONNECT operation (arch-exception); changed operations still fail",
    )
    args = parser.parse_args()

    retired = []
    try:
        base_doc = json.loads(args.base.read_text(encoding="utf-8"))
        candidate_doc = json.loads(args.candidate.read_text(encoding="utf-8"))
        base, _ = read_connect(base_doc)
        candidate, projected_paths = read_connect(candidate_doc)
        for path, contract in base.items():
            if path not in candidate:
                if not args.allow_removal:
                    raise ValueError(f"removed CONNECT {path}")
                retired.append(path)
                continue
            if candidate[path] != contract:
                raise ValueError(f"changed CONNECT {path}")
        if projected_paths:
            args.validation_spec.write_text(json.dumps({**candidate_doc, "paths": projected_paths}), encoding="utf-8")
    except (OSError, ValueError) as error:
        raise SystemExit(f"OpenAPI CONNECT: {error}") from error

    for path in retired:
        print(f"OpenAPI CONNECT: removed CONNECT {path} allowed by the arch-exception label")
    if base or candidate:
        print(f"OpenAPI CONNECT: checked {len(base)} existing and {len(candidate.keys() - base.keys())} new")


if __name__ == "__main__":
    main()
