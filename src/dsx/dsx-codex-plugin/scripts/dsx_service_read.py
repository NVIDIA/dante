# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Shared, bounded GET transport for LaunchLayer and VMaaS service readers.

The route catalog is an explicit observational subset of the bundled contracts.
It is not populated from an untrusted server's schema at runtime.
"""

import argparse
from read_output import emit
from datetime import datetime, timezone
import json
from pathlib import Path
import re
import ssl
import sys
import urllib.error
import urllib.parse
import urllib.request

from nico_common import registry_path
from nico_connections import load, validate
from nico_read import (MAX_RESPONSE, NoRedirect, ReadError, TIMEOUT, acquire_token,
                       redact, safe_failure, transport_failure)

ROUTES = json.loads(Path(__file__).with_name('dsx_read_routes.json').read_text())
PRODUCT_SERVICES = {
    'launchlayer': tuple(s for s in ROUTES if s != 'vm-images'),
    'vmaas': ('compute-provisioning', 'vm-images'),
}
MAX_PAGES = 20
MAX_ITEMS = 10000
IDENTIFIER = r'[A-Za-z0-9][A-Za-z0-9_.:-]{0,252}'


def load_service(connection, service):
    try:
        registry = load(registry_path())
        names = registry['connections']
        name = connection or registry.get('default')
        if not name and len(names) == 1:
            name = next(iter(names))
        if not name:
            raise ReadError('Select --connection NAME; no default or sole connection exists')
        if name not in names:
            raise ReadError('Selected connection does not exist')
        profile = names[name]
        validate(profile)
        if service not in profile.get('services', {}):
            raise ReadError('Requested service is not configured in the selected connection')
        return name, profile['services'][service]
    except ReadError:
        raise
    except (OSError, ValueError, KeyError, TypeError):
        raise ReadError('Cannot read a valid DSX service connection') from None


def select_route(product, service, path):
    if service not in PRODUCT_SERVICES[product]:
        raise ReadError('Service is outside this product reader')
    if not isinstance(path, str) or len(path) > 1024 or any(c in path for c in ('?', '#', '%', '\\')):
        raise ReadError('Path is outside the observational allowlist')
    if product == 'vmaas' and service == 'compute-provisioning' and not (path == '/v1/status' or path.startswith('/v1/virtual-instances')):
        raise ReadError('VMaaS reader only exposes virtual-instance operations and status')
    # Exact routes take precedence over parameters (tenants/settings, for example).
    for route in sorted(ROUTES[service], key=lambda value: ('{' in value, value)):
        pattern = re.sub(r'\\\{[^}]+\\\}', IDENTIFIER, re.escape(route))
        if re.fullmatch(pattern, path):
            return route, ROUTES[service][route]
    raise ReadError('Path is outside the observational allowlist')


def validate_query(rule, query, profile, path):
    if not isinstance(query, dict) or set(query) - set(rule['query']):
        raise ReadError('Query contains unsupported parameters')
    query = dict(query)
    org_key = rule.get('org_query')
    org = profile.get('org')
    if profile['scope'] == 'tenant' and not (org_key or rule.get('org_path')):
        raise ReadError('This route requires explicit deployment scope; it has no tenant selector')
    if org_key and org:
        if org_key in query and query[org_key] != org:
            raise ReadError('Organization must match the saved service connection')
        query[org_key] = org
    if rule.get('org_path') and org and path.rsplit('/', 1)[-1] != org:
        raise ReadError('Organization must match the saved service connection')
    for key, schema in rule['query'].items():
        if key not in query:
            if schema.get('required'):
                raise ReadError('Required query parameter is missing: ' + key)
            continue
        value = query[key]
        kind = schema.get('type', 'string')
        if (kind == 'string' and not isinstance(value, str) or
                kind == 'boolean' and type(value) is not bool or
                kind == 'integer' and type(value) is not int):
            raise ReadError('Query parameter has the wrong type: ' + key)
        if isinstance(value, str) and (len(value) > schema.get('maxLength', 1024) or any(ord(c) < 32 or ord(c) == 127 for c in value)):
            raise ReadError('Query string exceeds limits or contains control characters')
        if 'enum' in schema and value not in schema['enum']:
            raise ReadError('Unsupported query value: ' + key)
        if type(value) is int and not schema.get('minimum', -sys.maxsize) <= value <= schema.get('maximum', sys.maxsize):
            raise ReadError('Query number is outside bounds: ' + key)
    return query


def http_get(url, headers, ca_file=None, text_response=False):
    context = ssl.create_default_context(cafile=ca_file)
    opener = urllib.request.build_opener(NoRedirect(), urllib.request.HTTPSHandler(context=context))
    try:
        request = urllib.request.Request(url, method='GET', headers=headers)
        with opener.open(request, timeout=TIMEOUT) as response:
            raw = response.read(MAX_RESPONSE + 1)
            if len(raw) > MAX_RESPONSE:
                raise ReadError('Response exceeded the bounded read size')
            if not raw:
                return None
            try:
                return json.loads(raw)
            except (ValueError, UnicodeError):
                if text_response:
                    return raw.decode('utf-8')
                raise ReadError('Service returned invalid JSON') from None
    except urllib.error.HTTPError as error:
        with error:
            raw = error.read(4096)
        raise safe_failure('HTTP ' + str(error.code), raw) from None
    except ReadError:
        raise
    except (OSError, ValueError, urllib.error.URLError) as error:
        raise transport_failure(error) from None


class ServiceReader:
    def __init__(self, product, connection, service, profile):
        self.product = product
        self.connection = connection
        self.service = service
        self.profile = profile

    def read(self, path, query=None, all_pages=False):
        route, rule = select_route(self.product, self.service, path)
        query = validate_query(rule, query if query is not None else {}, self.profile, path)
        collection = 'collection' in rule
        paginated = rule.get('pagination') == 'page-limit-total'
        if all_pages and not collection:
            raise ReadError('--all requires a collection route')
        if all_pages and paginated and query.get('page', 1) != 1:
            raise ReadError('--all must start at page 1')
        headers = {'Accept': 'application/json'}
        token = None
        if self.profile['auth']['type'] != 'none':
            token = acquire_token(self.profile['auth'])
            headers['Authorization'] = 'Bearer ' + token
        evidence = {
            'connection': self.connection, 'product': self.product, 'service': self.service,
            'base_url': self.profile['base_url'], 'method': 'GET', 'path': path,
            'query': query, 'scope': self.profile['scope'], 'org': self.profile.get('org'),
            'observed_at': datetime.now(timezone.utc).isoformat(timespec='seconds'),
            'pages': 0, 'complete': False, 'requests': [],
            'contract': 'bundled snapshot; runtime version match unverified',
        }
        if collection:
            # Failed first reads still have a collection result, never missing data.
            evidence.update(data=[], returned=0)
        items = []
        seen = set()
        total = None
        count = MAX_PAGES if all_pages and paginated else 1
        for index in range(count):
            page_query = dict(query)
            if paginated:
                page_query.setdefault('page', 1)
                page_query.setdefault('limit', 100)
                page_query['page'] += index
            encoded = urllib.parse.urlencode({k: str(v).lower() if type(v) is bool else v for k, v in page_query.items()})
            url = self.profile['base_url'].rstrip('/') + path + ('?' + encoded if encoded else '')
            request = {'method': 'GET', 'url': url, 'outcome': 'pending'}
            evidence['requests'].append(request)
            try:
                body = http_get(url, headers, self.profile.get('ca_file'), rule.get('text_response', False))
                request['outcome'] = 'success'
                evidence['pages'] += 1
                if not collection:
                    evidence.update(data=body, complete=True)
                    break
                key = rule['collection']
                page_items = body if key == '' else body.get(key) if isinstance(body, dict) else None
                if paginated and isinstance(body, dict) and key in body and page_items is None and type(body.get('total')) is int and body['total'] == 0:
                    page_items = []
                    evidence['compatibility_notes'] = ['Service returned a null metering list with total=0; treated as empty']
                if not isinstance(page_items, list) or any(not isinstance(item, dict) for item in page_items):
                    raise ReadError('Collection response does not match the bundled contract; coverage unknown')
                if len(items) + len(page_items) > MAX_ITEMS:
                    raise ReadError('Collection exceeded the item bound; coverage incomplete')
                if paginated:
                    if not isinstance(body, dict) or any(type(body.get(k)) is not int for k in ('page', 'limit', 'total')):
                        raise ReadError('Invalid pagination metadata; coverage unknown')
                    if body['page'] != page_query['page'] or body['limit'] != page_query['limit'] or body['total'] < 0 or len(page_items) > body['limit']:
                        raise ReadError('Inconsistent pagination metadata; coverage unknown')
                    if total is not None and total != body['total']:
                        raise ReadError('Collection changed during pagination; coverage incomplete')
                    total = body['total']
                    identities = [json.dumps(item, sort_keys=True) for item in page_items]
                    if len(set(identities)) != len(identities) or seen.intersection(identities):
                        raise ReadError('Repeated records across pages; coverage incomplete')
                    seen.update(identities)
                items.extend(page_items)
                evidence.update(data=items, returned=len(items))
                if not paginated:
                    evidence.update(complete=True, coverage='complete per unpaginated snapshot contract')
                    break
                evidence.update(total=total, page=body['page'], limit=body['limit'])
                evidence['complete'] = page_query['page'] - index == 1 and len(items) == total
                if evidence['complete']:
                    break
                if not page_items or len(items) > total:
                    raise ReadError('Pagination ended before complete coverage')
            except ReadError as error:
                if request['outcome'] == 'pending':
                    request.update(outcome='error', error=str(error))
                evidence.update(error=str(error), complete=False)
                break
        if all_pages and not evidence['complete'] and 'error' not in evidence:
            evidence['error'] = 'Pagination bound reached; coverage incomplete'
        return redact(evidence, (token,) if token else ())


def main(product, argv=None):
    parser = argparse.ArgumentParser(description='Read bounded ' + product + ' service data from a saved connection.')
    parser.add_argument('--connection')
    parser.add_argument('--service', choices=PRODUCT_SERVICES[product], required=True)
    parser.add_argument('--path', help='Allowlisted absolute service path')
    parser.add_argument('--query', default='{}', help='Schema-supported query parameters as JSON')
    parser.add_argument('--all', action='store_true', help='Read all pages within bounds')
    parser.add_argument('--list-paths', action='store_true', help='List supported paths without connecting')
    parser.add_argument('--summary', action='store_true', help='Project at most 20 rows; preserve collection coverage')
    parser.add_argument('--output', help='Save full sanitized evidence to a new absolute file')
    args = parser.parse_args(argv)
    try:
        if args.list_paths:
            paths = []
            for path in ROUTES[args.service]:
                if product != 'vmaas' or args.service != 'compute-provisioning' or 'baremetal' not in path:
                    paths.append({'path': path, **ROUTES[args.service][path]})
            print(json.dumps(paths, indent=2))
            return 0
        if not args.path:
            raise ReadError('--path is required')
        # Validate routing before loading credentials or making any request.
        select_route(product, args.service, args.path)
        name, profile = load_service(args.connection, args.service)
        result = ServiceReader(product, name, args.service, profile).read(args.path, json.loads(args.query), args.all)
        emit(result, args.summary, args.output)
        return 1 if result.get('error') else 0
    except (ReadError, ValueError, OSError) as error:
        message = str(error) if isinstance(error, ReadError) else 'Invalid input or local service configuration'
        print(json.dumps({'service': args.service, 'complete': False, 'error': message}), file=sys.stderr)
        return 1
