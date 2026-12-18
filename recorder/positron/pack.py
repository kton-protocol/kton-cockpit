"""Packs the extension into recorder/.build/kton-recorder-<version>.vsix (no vsce needed).
Install into Positron's WSL server:
  ~/.positron-server/bin/<commit>/bin/positron-server --install-extension recorder/.build/kton-recorder-<version>.vsix
"""
import json, os, sys, zipfile

here = os.path.dirname(os.path.abspath(__file__))
pkg = json.load(open(os.path.join(here, "package.json")))
out_dir = os.path.join(here, "..", ".build")
os.makedirs(out_dir, exist_ok=True)
out = os.path.join(out_dir, f"{pkg['name']}-{pkg['version']}.vsix")
manifest = f'''<?xml version="1.0" encoding="utf-8"?>
<PackageManifest Version="2.0.0" xmlns="http://schemas.microsoft.com/developer/vsx-schema/2011">
  <Metadata>
    <Identity Language="en-US" Id="{pkg['name']}" Version="{pkg['version']}" Publisher="{pkg['publisher']}" TargetPlatform="universal"/>
    <DisplayName>{pkg['displayName']}</DisplayName>
    <Description xml:space="preserve">{pkg['description']}</Description>
    <Properties>
      <Property Id="Microsoft.VisualStudio.Code.Engine" Value="{pkg['engines']['vscode']}"/>
      <Property Id="Microsoft.VisualStudio.Code.ExtensionKind" Value="workspace"/>
    </Properties>
  </Metadata>
  <Installation><InstallationTarget Id="Microsoft.VisualStudio.Code"/></Installation>
  <Dependencies/>
  <Assets><Asset Type="Microsoft.VisualStudio.Code.Manifest" Path="extension/package.json" Addressable="true"/></Assets>
</PackageManifest>'''
types = '''<?xml version="1.0" encoding="utf-8"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension=".json" ContentType="application/json"/><Default Extension=".js" ContentType="application/javascript"/><Default Extension=".vsixmanifest" ContentType="text/xml"/><Default Extension=".css" ContentType="text/css"/><Default Extension=".svg" ContentType="image/svg+xml"/></Types>'''
# The same source gives the same bytes: every entry has a fixed date, fixed permissions and a fixed order, so a
# VSIX someone rebuilds from the commit is byte-identical to the one shipped (no file's mtime goes into the zip).
def add(z, name, data):
    zi = zipfile.ZipInfo(name, date_time=(1980, 1, 1, 0, 0, 0))
    zi.compress_type = zipfile.ZIP_DEFLATED
    zi.create_system = 3
    zi.external_attr = 0o644 << 16
    z.writestr(zi, data)

def read(path):
    with open(path, "rb") as f:
        return f.read()

with zipfile.ZipFile(out, "w", zipfile.ZIP_DEFLATED) as z:
    add(z, "[Content_Types].xml", types)
    add(z, "extension.vsixmanifest", manifest)
    for f in ("package.json", "extension.js", "newrun.js", "reprolocal.js", "recorderverbs.js", "words.js", "storystate.js", "improvesignin.js", "externalurl.js", "tokenfile.js", "runsteps.js"):
        add(z, "extension/" + f, read(os.path.join(here, f)))
    for f in sorted(os.listdir(os.path.join(here, "media"))):
        add(z, "extension/media/" + f, read(os.path.join(here, "media", f)))
print(out)
