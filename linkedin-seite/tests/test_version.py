"""Version consistency (CLAUDE.md: the version stands in the contract head, README head and CHANGELOG)."""
from pathlib import Path
import re
import unittest

ROOT = Path(__file__).resolve().parents[1]


def triple(text):
    return tuple(int(part) for part in text.split('.'))


@unittest.skipUnless((ROOT/'README.md').exists(), 'plugin files not mounted')
class Version(unittest.TestCase):
    def read(self, name):
        return (ROOT/name).read_text(encoding='utf-8')

    def versions(self):
        contract = re.match(r'# linkedin-seite (\d+\.\d+\.\d+) — Modulvertrag', self.read('CLAUDE.md'))
        readme = re.match(r'# LinkedIn-Seite (\d+\.\d+\.\d+) — ', self.read('README.md'))
        changelog = re.search(r'^## (\d+\.\d+\.\d+) — \d{4}-\d{2}-\d{2}$', self.read('CHANGELOG.md'), re.M)
        for found in (contract, readme, changelog):
            self.assertIsNotNone(found)
        return contract.group(1), readme.group(1), changelog.group(1)

    def test_contract_readme_and_newest_changelog_entry_agree(self):
        contract, readme, changelog = self.versions()
        self.assertEqual(contract, readme)
        self.assertEqual(readme, changelog)

    def test_oauth_tolerance_fix_ships_from_0_1_1_with_its_changelog_entry(self):
        self.assertGreaterEqual(triple(self.versions()[2]), (0, 1, 1))
        section = re.search(r'^## 0\.1\.1 — .*?(?=^## |\Z)', self.read('CHANGELOG.md'), re.M | re.S)
        self.assertIsNotNone(section)
        self.assertIn('JanuaPort/januaport#1237', section.group(0))

    def test_stage_b1_ships_as_0_2_0_with_its_changelog_entry(self):
        self.assertGreaterEqual(triple(self.versions()[2]), (0, 2, 0))
        section = re.search(r'^## 0\.2\.0 — .*?(?=^## |\Z)', self.read('CHANGELOG.md'), re.M | re.S)
        self.assertIsNotNone(section)
        for phrase in ('JanuaPort/januaport#1237', 'Stufe B1', 'redaktion_freigabe', 'w_organization_social',
                       'w_organization_social_feed'):
            self.assertIn(phrase, section.group(0))

    def test_f4_ships_from_0_3_0_with_its_changelog_entry(self):
        self.assertGreaterEqual(triple(self.versions()[2]), (0, 3, 0))
        section = re.search(r'^## 0\.3\.0 — .*?(?=^## |\Z)', self.read('CHANGELOG.md'), re.M | re.S)
        self.assertIsNotNone(section)
        self.assertIn('#1306', section.group(0))

    def test_the_one_grant_ships_from_0_3_1_with_its_changelog_entry(self):
        self.assertGreaterEqual(triple(self.versions()[2]), (0, 3, 1))
        section = re.search(r'^## 0\.3\.1 — .*?(?=^## |\Z)', self.read('CHANGELOG.md'), re.M | re.S)
        self.assertIsNotNone(section)
        for phrase in ('JanuaPort/januaport#1237', '--gesamt', 'plugin-linkedin-seite-oauth', 'GRANT_SCOPES',
                       'plugin-linkedin-seite-post-oauth', 'Serverprozess'):
            self.assertIn(phrase, section.group(0))

    def test_stage_b3_ships_from_0_4_0_with_its_changelog_entry(self):
        self.assertGreaterEqual(triple(self.versions()[2]), (0, 4, 0))
        section = re.search(r'^## 0\.4\.0 — .*?(?=^## |\Z)', self.read('CHANGELOG.md'), re.M | re.S)
        self.assertIsNotNone(section)
        for phrase in ('JanuaPort/januaport#1237', 'Stufe B3', 'r_organization_social_feed', 'linkedin-seite-community',
                       'comments', 'reply', 'tagesliste', 'daily_cap', '--gesamt', 'Versuche', 'T1'):
            self.assertIn(phrase, section.group(0))

    def test_the_thread_urn_fix_ships_from_0_4_1_with_its_changelog_entry(self):
        self.assertGreaterEqual(triple(self.versions()[2]), (0, 4, 1))
        section = re.search(r'^## 0\.4\.1 — .*?(?=^## |\Z)', self.read('CHANGELOG.md'), re.M | re.S)
        self.assertIsNotNone(section)
        for phrase in ('JanuaPort/januaport#1237', 'ugcPost', 'share', 'activity', 'Formdiagnose', 'grund=', 'L1', 'L2',
                       'nicht_lesbar', 'Digest', 'nicht live belegt'):
            self.assertIn(phrase, section.group(0))

    def test_the_audit_fixes_ship_from_0_4_2_with_their_changelog_entry(self):
        self.assertGreaterEqual(triple(self.versions()[2]), (0, 4, 2))
        section = re.search(r'^## 0\.4\.2 — .*?(?=^## |\Z)', self.read('CHANGELOG.md'), re.M | re.S)
        self.assertIsNotNone(section)
        for phrase in ('JanuaPort/januaport#1435', 'JanuaPort/januaport#1438'):
            self.assertIn(phrase, section.group(0))

    def test_the_base_image_update_ships_from_0_4_3_with_its_changelog_entry(self):
        self.assertGreaterEqual(triple(self.versions()[2]), (0, 4, 3))
        section = re.search(r'^## 0\.4\.3 — .*?(?=^## |\Z)', self.read('CHANGELOG.md'), re.M | re.S)
        self.assertIsNotNone(section)
        self.assertIn('JanuaPort/januaport#2125', section.group(0))

    def test_the_fixed_default_version_ships_consistently_as_0_4_4(self):
        self.assertEqual(self.versions(), ('0.4.4',)*3)
        self.assertIn('org.opencontainers.image.version="0.4.4"', self.read('Dockerfile'))
        self.assertIn("'version': '0.4.4'", self.read('linkedin_seite/gateway.py'))
        section = re.search(r'^## 0\.4\.4 — .*?(?=^## |\Z)', self.read('CHANGELOG.md'), re.M | re.S)
        self.assertIsNotNone(section)
        for phrase in ('JanuaPort/januaport#2254', '202611'):
            self.assertIn(phrase, section.group(0))


if __name__ == '__main__':
    unittest.main()
