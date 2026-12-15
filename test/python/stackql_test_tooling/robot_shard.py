import argparse
import collections
import hashlib
import os
import re
import sys

from robot.api import ExecutionResult, SuiteVisitor, TestSuiteBuilder
from robot.errors import DataError


_SHARD_GROUP_TAG_PREFIX = 'shard-group:'

# Report directories are named after the uploaded artifact, which encodes the
# (platform, db backend) group plus the shard coordinates of the run.
_REPORT_DIR_PATTERN = re.compile(
    r'^robot-output-(?P<group>.+)-shard-(?P<index>\d+)-of-(?P<count>\d+)$'
)

_OUTPUT_FILE_NAME = 'output.xml'

_NOT_RUN_STATUS = 'NOT RUN'


class ShardByTest(SuiteVisitor):
    """Select one deterministic shard while keeping tagged tests together."""

    def __init__(self, shard_index, shard_count):
        self.shard_index = int(shard_index)
        self.shard_count = int(shard_count)
        if self.shard_count < 1:
            raise ValueError('shard count must be positive')
        if not 1 <= self.shard_index <= self.shard_count:
            raise ValueError('shard index must be between 1 and the shard count')

    def start_suite(self, suite):
        suite.tests = [
            test for test in suite.tests
            if self._shard_for(self._shard_key(test)) == self.shard_index
        ]

    def end_suite(self, suite):
        suite.suites = [child for child in suite.suites if child.test_count > 0]

    def _shard_for(self, test_name):
        digest = hashlib.sha256(test_name.encode('utf-8')).digest()
        return int.from_bytes(digest[:8], 'big') % self.shard_count + 1

    def _shard_key(self, test):
        group_tags = [
            str(tag).lower() for tag in test.tags
            if str(tag).lower().startswith(_SHARD_GROUP_TAG_PREFIX)
        ]
        if len(group_tags) > 1:
            raise ValueError(f'test {test.full_name} has multiple shard group tags')
        return group_tags[0] if group_tags else test.full_name


class ShardBySuite(ShardByTest):
    """Assign whole suite files to collections, largest test counts first."""

    def start_suite(self, suite):
        if suite.parent is not None:
            return

        # Keep suites with shared state together while preserving source order.
        collections_by_state = []
        for child in self._walk(suite):
            if not child.tests:
                continue
            suites = [child]
            tags = {
                str(tag).lower()
                for test in child.tests
                for tag in test.tags
                if str(tag).lower().startswith(_SHARD_GROUP_TAG_PREFIX)
            }
            for other_suites, other_tags in collections_by_state[:]:
                if tags & other_tags:
                    suites.extend(other_suites)
                    tags.update(other_tags)
                    collections_by_state.remove((other_suites, other_tags))
            collections_by_state.append((suites, tags))

        loads = [0] * self.shard_count
        for suites, _ in sorted(
            collections_by_state,
            key=lambda group: (-sum(len(child.tests) for child in group[0]), group[0][0].full_name),
        ):
            size = sum(len(child.tests) for child in suites)
            index = loads.index(min(loads))
            loads[index] += size
            if index + 1 != self.shard_index:
                for child in suites:
                    child.tests.clear()

    def _walk(self, suite):
        yield suite
        for child in suite.suites:
            yield from self._walk(child)


def _expected_tests(source):
    """Every test in the source tree, parsed with no shard modifier applied."""
    suite = TestSuiteBuilder().build(source)
    return collections.Counter(test.full_name for test in suite.all_tests)


def _collect_report_dirs(reports_dir):
    """Map group name to {shard index: (shard count, report dir)}."""
    errors = []
    groups = collections.defaultdict(dict)
    if not os.path.isdir(reports_dir):
        return groups, [f'reports dir not found: {reports_dir}']
    for entry in sorted(os.listdir(reports_dir)):
        matched = _REPORT_DIR_PATTERN.match(entry)
        if matched is None:
            errors.append(f'unrecognised entry in reports dir: {entry}')
            continue
        index = int(matched.group('index'))
        if index in groups[matched.group('group')]:
            errors.append(f'duplicate report for shard {index}: {entry}')
            continue
        groups[matched.group('group')][index] = (
            int(matched.group('count')),
            os.path.join(reports_dir, entry),
        )
    return groups, errors


def _verify_group(group, shards, expected):
    """Assert that the shards of one group ran exactly the expected tests."""
    errors = []
    shard_counts = {count for count, _ in shards.values()}
    if len(shard_counts) != 1:
        return [f'{group}: inconsistent shard counts {sorted(shard_counts)}'], {}, {}, '—'
    shard_count = shard_counts.pop()
    absent_shards = sorted(set(range(1, shard_count + 1)) - set(shards))
    surplus_shards = sorted(set(shards) - set(range(1, shard_count + 1)))
    if absent_shards:
        errors.append(f'{group}: no report for shards {absent_shards} of {shard_count}')
    if surplus_shards:
        errors.append(f'{group}: reports for out of range shards {surplus_shards} of {shard_count}')
    observed = collections.Counter()
    statuses = collections.Counter()
    report_counts = {}
    for index in sorted(shards):
        output_path = os.path.join(shards[index][1], _OUTPUT_FILE_NAME)
        if not os.path.isfile(output_path):
            errors.append(f'{group}: shard {index} has no {_OUTPUT_FILE_NAME}')
            continue
        try:
            shard_tests = list(ExecutionResult(output_path).suite.all_tests)
        except DataError as error:
            errors.append(f'{group}: cannot read shard {index}: {error}')
            continue
        report_counts[index] = len(shard_tests)
        print(f'{group}: shard {index} of {shard_count} reported {len(shard_tests)} tests')
        for test in shard_tests:
            observed[test.full_name] += 1
            statuses[test.status] += 1
            if test.status == _NOT_RUN_STATUS:
                errors.append(f'{group}: test not run: {test.full_name}')
    for name in sorted((expected - observed).elements()):
        errors.append(f'{group}: expected test absent from every shard: {name}')
    for name in sorted((observed - expected).elements()):
        errors.append(f'{group}: test reported more often than expected: {name}')
    expected_total = sum(expected.values())
    observed_total = sum(observed.values())
    print(f'{group}: {observed_total} tests reported, {expected_total} expected')
    if observed_total != expected_total:
        errors.append(
            f'{group}: total test count {observed_total} does not match expected {expected_total}'
        )
    return errors, statuses, report_counts, shard_count


def verify_shards(source, reports_dir, expected_groups, summary=None, skip_reason=None):
    """Compare each group's reports with the independent source inventory."""
    expected = _expected_tests(source)
    if not expected:
        return [f'no tests found in {source}']
    groups, errors = ({}, []) if skip_reason else _collect_report_dirs(reports_dir)
    for group in sorted(set(groups) - set(expected_groups)):
        errors.append(f'{group}: reports found for a group that is not expected')

    if summary:
        print('| Platform / configuration | Status | Expected | Reported | Passed | Failed | Skipped | Shard counts |', file=summary)
        print('| --- | --- | ---: | ---: | ---: | ---: | ---: | --- |', file=summary)

    for group in expected_groups:
        if skip_reason:
            if summary:
                print(f'| `{group}` | ⚪ Not scheduled | {sum(expected.values()):,} | — | — | — | — | — |', file=summary)
            continue

        if group in groups:
            group_errors, statuses, counts, shard_count = _verify_group(group, groups[group], expected)
        else:
            group_errors = [f'{group}: no reports found']
            statuses, counts, shard_count = {}, {}, '—'
        errors.extend(group_errors)

        if summary:
            status = '❌ Incomplete coverage' if group_errors else '✅ Verified'
            if not group_errors and statuses.get('FAIL'):
                status = '❌ Tests failed'
            shards = ', '.join(f'{index}: {count:,}' for index, count in counts.items()) or '—'
            print(
                f'| `{group}` | {status} | {sum(expected.values()):,} | '
                f'{sum(statuses.values()):,} | {statuses.get("PASS", 0):,} | '
                f'{statuses.get("FAIL", 0):,} | {statuses.get("SKIP", 0):,} | {shards} / {shard_count} |',
                file=summary,
            )

    if summary:
        print(file=summary)
        if skip_reason:
            print(skip_reason, file=summary)
        else:
            print('Coverage checks test identities and counts. Reported totals include Robot skips.', file=summary)
            if errors:
                print('See the verification step log for coverage errors.', file=summary)
        print(file=summary)
    return errors


def main():
    parser = argparse.ArgumentParser(
        description='Assert that sharded robot runs cover every test in the source.'
    )
    parser.add_argument('--source', required=True)
    parser.add_argument('--reports-dir', required=True)
    parser.add_argument('--expected-group', action='append', required=True)
    parser.add_argument('--summary-title')
    parser.add_argument('--skip-reason')
    args = parser.parse_args()
    summary_path = os.environ.get('GITHUB_STEP_SUMMARY')
    if args.summary_title and summary_path:
        with open(summary_path, 'a', encoding='utf-8') as summary:
            print(f'## {args.summary_title}\n', file=summary)
            errors = verify_shards(
                args.source, args.reports_dir, args.expected_group, summary, args.skip_reason,
            )
    else:
        errors = verify_shards(
            args.source, args.reports_dir, args.expected_group, skip_reason=args.skip_reason,
        )
    for error in errors:
        print(f'SHARD VERIFICATION FAILURE: {error}', file=sys.stderr)
    if errors:
        sys.exit(1)
    print('shard verification NOT SCHEDULED' if args.skip_reason else 'shard verification PASSED')


if __name__ == '__main__':
    main()
