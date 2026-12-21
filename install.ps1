# NAME
#        install.ps1 - installs the o3s binary on Windows and the launcher that starts its host process
#
# SYNOPSIS
#        irm https://github.com/agentic-software-engineers/o3s/releases/latest/download/install.ps1 | iex
#        & ([scriptblock]::Create((irm <release>/install.ps1))) [-Version <X.Y.Z[-rc.N]>] [-NoPathUpdate]
#
# DESCRIPTION
#        Downloads the o3s binary of a release for this machine's architecture and o3sw, the windowless
#        launcher Task Scheduler starts the home's host process through, checks both against the
#        release's checksums, installs them side by side to %LOCALAPPDATA%\o3s\bin, puts that folder on
#        the user's PATH, and names the command that verifies their build attestation by hand. Takes the
#        latest stable release, and -Version a given release. Every home runs in its VM on Windows' own
#        Hyper-V, whose guest brings the devcontainer CLI, so the binaries are all this machine needs.
#
# ENVIRONMENT
#        O3S_INSTALL_DIR             where the binaries go (default: %LOCALAPPDATA%\o3s\bin)
#        O3S_RELEASE_URL             where the release's files come from (default: GitHub releases)
#
# SEE ALSO
#        install.sh, o3s init, .github/workflows/publish.yaml
param(
	# The release to install, the latest stable release where it stays empty
	[string]$Version = '',
	# Leave the user's PATH as it is
	[switch]$NoPathUpdate
)

# Add-UserPath appends a folder to the user's PATH in the registry, keeping the variables the PATH names unexpanded, and
# tells running programs the environment changed, so a new terminal finds the folder.
function Add-UserPath {
	param([string]$Folder)
	$key = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey('Environment', $true)
	$path = $key.GetValue('Path', '', [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
	$kind = [Microsoft.Win32.RegistryValueKind]::String
	# Keep the kind of the PATH the user holds, so its variables expand as they did
	if ($null -ne $key.GetValue('Path')) {
		$kind = $key.GetValueKind('Path')
	}
	$key.SetValue('Path', ((@($path.TrimEnd(';'), $Folder) | Where-Object { $_ }) -join ';'), $kind)
	$key.Close()
	# Declare the call that announces the change once per session
	if (-not ('O3s.Environment' -as [Type])) {
		Add-Type -Namespace O3s -Name Environment -MemberDefinition @'
[DllImport("user32.dll", SetLastError = true, CharSet = CharSet.Auto)]
public static extern IntPtr SendMessageTimeout(IntPtr hWnd, uint Msg, UIntPtr wParam, string lParam, uint fuFlags, uint uTimeout, out UIntPtr lpdwResult);
'@
	}
	$result = [UIntPtr]::Zero
	[O3s.Environment]::SendMessageTimeout([IntPtr]0xffff, 0x1a, [UIntPtr]::Zero, 'Environment', 2, 5000, [ref]$result) | Out-Null
}

# Install-Release installs the binaries of a release, apart from the session that runs the script.
function Install-Release {
	param([string]$Version, [switch]$NoPathUpdate)
	$ErrorActionPreference = 'Stop'

	$repo = 'agentic-software-engineers/o3s'
	$signer = "$repo/.github/workflows/publish.yaml"

	$machine = [Environment]::GetEnvironmentVariable('PROCESSOR_ARCHITECTURE', 'Machine')
	# Read the process's architecture where the machine's own stays unnamed
	if (-not $machine) {
		$machine = $env:PROCESSOR_ARCHITECTURE
	}
	# Name each architecture by the name the release gives it
	switch ($machine) {
		'AMD64' { $arch = 'amd64' }
		'ARM64' { $arch = 'arm64' }
		default { throw "install.ps1: o3s ships for amd64 and arm64, and this machine is $machine" }
	}
	$assets = @("o3s-windows-$arch.exe", "o3sw-windows-$arch.exe")

	$base = "https://github.com/$repo/releases/latest/download"
	# Take the release the user named
	if ($Version) {
		$base = "https://github.com/$repo/releases/download/v$($Version.TrimStart('v'))"
	}
	# Take the files from where the environment points, a mirror or a test
	if ($env:O3S_RELEASE_URL) {
		$base = $env:O3S_RELEASE_URL.TrimEnd('/')
	}
	# Offer TLS 1.2 where the runtime picks from a list of its own, as Windows PowerShell does, over the system's choice
	if ([Net.ServicePointManager]::SecurityProtocol -ne [Net.SecurityProtocolType]::SystemDefault) {
		[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
	}

	$tmp = Join-Path ([IO.Path]::GetTempPath()) ([IO.Path]::GetRandomFileName())
	New-Item -ItemType Directory -Path $tmp | Out-Null
	# Remove the downloads however the install ends
	try {
		$web = New-Object Net.WebClient
		# Fetch the checksums and every binary
		foreach ($name in @('checksums.txt') + $assets) {
			# Name the file that failed to download
			try {
				$web.DownloadFile("$base/$name", (Join-Path $tmp $name))
			} catch {
				throw "install.ps1: failed to download $name from $base"
			}
		}
		$lines = Get-Content -LiteralPath (Join-Path $tmp 'checksums.txt')
		# Check every binary against its line in the checksums
		foreach ($name in $assets) {
			$want = ''
			# Read every line of the checksums
			foreach ($line in $lines) {
				$sum, $file = $line -split '  ', 2
				# Take the checksum of the line that names the binary
				if ($file -eq $name) {
					$want = $sum
				}
			}
			# Stop where the checksums lack the binary
			if (-not $want) {
				throw "install.ps1: checksums.txt names no $name"
			}
			# Stop where the download differs, before anything installs
			if ((Get-FileHash -Algorithm SHA256 -LiteralPath (Join-Path $tmp $name)).Hash -ne $want) {
				throw "install.ps1: $name differs from its line in checksums.txt, so the download stays uninstalled"
			}
		}

		$dir = $env:O3S_INSTALL_DIR
		# Install to the user's own programs folder where the environment names no other
		if (-not $dir) {
			$dir = Join-Path $env:LOCALAPPDATA 'o3s\bin'
		}
		New-Item -ItemType Directory -Force -Path $dir | Out-Null
		$o3s = Join-Path $dir 'o3s.exe'
		$o3sw = Join-Path $dir 'o3sw.exe'
		Move-Item -Force -LiteralPath (Join-Path $tmp $assets[0]) -Destination $o3s
		Move-Item -Force -LiteralPath (Join-Path $tmp $assets[1]) -Destination $o3sw
	} finally {
		Remove-Item -Recurse -Force -LiteralPath $tmp
	}

	$installed = & $o3s --version
	# Stop where the installed binary fails to run
	if ($LASTEXITCODE -ne 0) {
		throw "install.ps1: $o3s --version failed"
	}
	Write-Output "Installed $installed to $o3s"
	Write-Output "Verify its build attestation with: gh attestation verify $o3s --repo $repo --signer-workflow $signer"
	Write-Output "Verify the launcher's with: gh attestation verify $o3sw --repo $repo --signer-workflow $signer"

	$onPath = ($env:Path -split ';') -contains $dir
	# Put the folder on the user's PATH, unless it is there or the user keeps PATH by hand
	if (-not $onPath -and -not $NoPathUpdate) {
		Add-UserPath $dir
		$env:Path = "$env:Path;$dir"
		Write-Output "Added $dir to your PATH, which every new terminal finds"
	}
	# Show how to reach the binary from a folder outside the PATH
	if (-not $onPath -and $NoPathUpdate) {
		Write-Output "Add $dir to your PATH"
	}

	Write-Output ''
	Write-Output 'Next: o3s init'
}

Install-Release -Version $Version -NoPathUpdate:$NoPathUpdate
