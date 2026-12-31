# NAME
#        install.ps1 - installs the o3s binary on Windows and the launcher that starts its host process
#
# SYNOPSIS
#        irm https://github.com/agentic-software-engineers/o3s/releases/latest/download/install.ps1 | iex
#        & ([scriptblock]::Create((irm <release>/install.ps1))) [-Rc | -Version <X.Y.Z[-rc.N]>] [-NoPathUpdate]
#
# DESCRIPTION
#        Downloads the o3s binary of a release for this machine's architecture and o3sw, the windowless
#        launcher Task Scheduler starts the home's host process through, checks both against the
#        release's checksums, installs them side by side to %LOCALAPPDATA%\o3s\bin under the binary's
#        channel name, puts that folder on the user's PATH, and names the command that verifies their
#        build attestation by hand. The latest stable release goes to o3s.exe. -Rc takes the newest
#        release candidate where it ranks above the latest release, and the latest release otherwise,
#        as o3s-rc.exe, and -Version a given release as o3s-<version>.exe. Each updates within its
#        channel, and every channel shares the launcher. A program that runs during the install, such
#        as a home's host process, moves aside and keeps its release until it restarts. Every home runs
#        in its VM on Windows' own Hyper-V, whose guest brings the devcontainer CLI, so the binaries
#        are all this machine needs.
#
# ENVIRONMENT
#        O3S_INSTALL_DIR             where the binaries go (default: %LOCALAPPDATA%\o3s\bin)
#        O3S_RELEASE_URL             where the release's files come from (default: GitHub releases)
#        O3S_RELEASES_FEED           the releases feed -Rc reads (default: GitHub's releases.atom)
#        O3S_RELEASES_URL            where -Rc reads the latest release (default: GitHub releases)
#
# SEE ALSO
#        install.sh, o3s init, .github/workflows/publish.yaml
param(
	# Leave the user's PATH as it is
	[switch]$NoPathUpdate,
	# Take the newest release, release candidates included, as o3s-rc.exe
	[switch]$Rc,
	# The release to install as o3s-<version>.exe, the latest stable release as o3s.exe where it stays empty
	[string]$Version = ''
)

# Get-UserPath reads the user's PATH from the registry with its variables unexpanded, as the user holds it.
function Get-UserPath {
	$key = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey('Environment')
	# Read an empty PATH where the user holds none
	if ($null -eq $key) {
		return ''
	}
	$path = $key.GetValue('Path', '', [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
	$key.Close()
	return $path
}

# Get-Sha256 reads a file's SHA-256 checksum in hex through .NET, which every PowerShell holds whatever modules it
# loads.
function Get-Sha256 {
	param([string]$Path)
	$stream = [IO.File]::OpenRead($Path)
	# Close the file however the hashing ends
	try {
		$sha = [Security.Cryptography.SHA256]::Create()
		# Release the hasher however the hashing ends
		try {
			return ([BitConverter]::ToString($sha.ComputeHash($stream)) -replace '-', '').ToLowerInvariant()
		} finally {
			$sha.Dispose()
		}
	} finally {
		$stream.Dispose()
	}
}

# Invoke-Download runs a download five times at most, as install.sh's curl --retry does, waiting one, two, four and
# eight seconds between the tries, and hands back what the download gives. A failure that passes, a connection that
# fails or a server that is busy or times out, tries again, and any other failure stops at once. The download reads
# the caller's variables, so the function's own names stay apart from them.
function Invoke-Download {
	param([scriptblock]$Download)
	# Try the download until it passes, the failure stays, or the tries run out
	for ($try = 1; ; $try++) {
		# Hand back what the download gives once it passes
		try {
			return & $Download
		} catch {
			$failure = $_.Exception
			# Find the web failure within the error PowerShell wraps around it
			while ($failure -and -not ($failure -is [Net.WebException])) {
				$failure = $failure.InnerException
			}
			$passing = $false
			# Read whether the failure passes: no answer at all, or an answer that names a busy server
			if ($failure) {
				$busy = @(408, 429, 500, 502, 503, 504)
				$passing = $null -eq $failure.Response -or $busy -contains [int]$failure.Response.StatusCode
			}
			# Stop on a failure that stays, or on the last try
			if (-not $passing -or $try -ge 5) {
				throw
			}
			Start-Sleep -Seconds ([Math]::Pow(2, $try - 1))
		}
	}
}

# Install-Program puts a program in place over the one installed before, which Windows lets a running program's file be
# renamed for but not replaced. The program before moves aside to a hidden .<name>.old beside it, which goes once
# nothing runs it. Hands back the program's path where the one before was running.
function Install-Program {
	param([string]$Source, [string]$Target)
	$old = Join-Path (Split-Path -Parent $Target) ('.' + (Split-Path -Leaf $Target) + '.old')
	# Clear the program an earlier install moved aside, which goes once nothing runs it
	if (Test-Path -LiteralPath $old) {
		Remove-Item -Force -LiteralPath $old -ErrorAction SilentlyContinue
	}
	# Stop where a program from an earlier install still runs from its old name
	if (Test-Path -LiteralPath $old) {
		throw "install.ps1: $old still runs from an earlier install, so close it and install again"
	}
	# Move the program before aside, which works while it runs
	if (Test-Path -LiteralPath $Target) {
		Move-Item -LiteralPath $Target -Destination $old
		$file = Get-Item -Force -LiteralPath $old
		$file.Attributes = $file.Attributes -bor [IO.FileAttributes]::Hidden
	}
	Move-Item -LiteralPath $Source -Destination $Target
	# Remove the program before where nothing runs it, and name the program where it runs
	if (Test-Path -LiteralPath $old) {
		Remove-Item -Force -LiteralPath $old -ErrorAction SilentlyContinue
		# Name the program whose file a running process still holds
		if (Test-Path -LiteralPath $old) {
			return $Target
		}
	}
}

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

# Select-HighestRelease picks the highest release among versions, as o3s update does: a release names three numbers and
# a release candidate's -rc.N where it is one, ranks by semver, and stands above its candidates.
function Select-HighestRelease {
	param([string[]]$Versions)
	$best = ''
	$top = $null
	# Rank every version that names a release
	foreach ($candidate in $Versions) {
		# Pass over a version outside the releases
		if ($candidate -notmatch '^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-rc\.(0|[1-9][0-9]*))?$') {
			continue
		}
		$rc = [decimal]0
		# Read the candidate's number where the version is one
		if ($Matches[5]) {
			$rc = [decimal]$Matches[5]
		}
		$key = @([decimal]$Matches[1], [decimal]$Matches[2], [decimal]$Matches[3], [decimal](-not $Matches[4]), $rc)
		$i = 0
		# Find the first number that differs from the highest so far
		while ($null -ne $top -and $i -lt 5 -and $key[$i] -eq $top[$i]) {
			$i++
		}
		# Take the version as the highest where it is the first or ranks above
		if ($null -eq $top -or ($i -lt 5 -and $key[$i] -gt $top[$i])) {
			$best = $candidate
			$top = $key
		}
	}
	return $best
}

# Get-LatestRelease reads the version the releases page's latest address leads to, as o3s update does, and nothing where
# the page names none.
function Get-LatestRelease {
	param([string]$Page)
	$request = [Net.WebRequest]::Create("$Page/latest")
	$request.Method = 'HEAD'
	$request.AllowAutoRedirect = $false
	# Take the answer, which PowerShell 7's runtime hands over within an error for a redirect
	try {
		$response = $request.GetResponse()
	} catch [Net.WebException] {
		$response = $_.Exception.Response
	}
	# Name no release where the page stays out of reach
	if (-not $response) {
		return ''
	}
	$location = [string]$response.Headers['Location']
	$response.Close()
	return Select-HighestRelease @(($location -split '/tag/v')[-1])
}

# Install-Release installs the binaries of a release, apart from the session that runs the script.
function Install-Release {
	param([switch]$NoPathUpdate, [switch]$Rc, [string]$Version)
	$ErrorActionPreference = 'Stop'

	# Turn away a call that names both the candidates' channel and a given release
	if ($Rc -and $Version) {
		throw 'install.ps1: -Rc takes the newest release and -Version a given one, so name one of them'
	}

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

	# Offer TLS 1.2 where the runtime picks from a list of its own, as Windows PowerShell does, over the system's choice
	if ([Net.ServicePointManager]::SecurityProtocol -ne [Net.SecurityProtocolType]::SystemDefault) {
		[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
	}
	$Version = $Version.TrimStart('v')
	$binary = 'o3s.exe'
	# Name a pinned binary after the release it keeps
	if ($Version) {
		$binary = "o3s-$Version.exe"
	}
	# Take the newest release for the candidates' channel: the highest candidate the releases feed names where it ranks
	# above the latest release, which a stable release becomes once it passes its smoke test
	if ($Rc) {
		$page = "https://github.com/$repo/releases"
		# Read the releases page from where the environment points, a mirror or a test
		if ($env:O3S_RELEASES_URL) {
			$page = $env:O3S_RELEASES_URL.TrimEnd('/')
		}
		$latest = Get-LatestRelease $page
		# Stop where the releases page names no latest release
		if (-not $latest) {
			throw "install.ps1: no latest release on the releases page $page"
		}
		$feed = "https://github.com/$repo/releases.atom"
		# Read the feed from where the environment points, a mirror or a test
		if ($env:O3S_RELEASES_FEED) {
			$feed = $env:O3S_RELEASES_FEED
		}
		# Name the feed that failed to load
		try {
			$atom = Invoke-Download { (New-Object Net.WebClient).DownloadString($feed) }
		} catch {
			throw "install.ps1: failed to read the releases feed $feed"
		}
		$candidates = [regex]::Matches($atom, 'releases/tag/v([^"]+-rc\.[^"]+)') | ForEach-Object { $_.Groups[1].Value }
		$Version = Select-HighestRelease (@($candidates) + $latest)
		$binary = 'o3s-rc.exe'
		Write-Output "Taking the newest release, $Version"
	}

	$base = "https://github.com/$repo/releases/latest/download"
	# Take the release the user named or the feed led to
	if ($Version) {
		$base = "https://github.com/$repo/releases/download/v$Version"
	}
	# Take the files from where the environment points, a mirror or a test
	if ($env:O3S_RELEASE_URL) {
		$base = $env:O3S_RELEASE_URL.TrimEnd('/')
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
				Invoke-Download { $web.DownloadFile("$base/$name", (Join-Path $tmp $name)) }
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
			if ((Get-Sha256 (Join-Path $tmp $name)) -ne $want) {
				throw "install.ps1: $name differs from its line in checksums.txt, so the download stays uninstalled"
			}
		}

		$dir = $env:O3S_INSTALL_DIR
		# Install to the user's own programs folder where the environment names no other
		if (-not $dir) {
			$dir = Join-Path $env:LOCALAPPDATA 'o3s\bin'
		}
		New-Item -ItemType Directory -Force -Path $dir | Out-Null
		$o3s = Join-Path $dir $binary
		$o3sw = Join-Path $dir 'o3sw.exe'
		$held = @(Install-Program (Join-Path $tmp $assets[0]) $o3s) + @(Install-Program (Join-Path $tmp $assets[1]) $o3sw) | Where-Object { $_ }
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
	# Name each program that ran during the install, which keeps the release before until it restarts
	foreach ($program in $held) {
		Write-Output "$program keeps running the release before until it restarts"
	}

	$onPath = ((Get-UserPath) -split ';') -contains $dir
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
	Write-Output "Next: $([IO.Path]::GetFileNameWithoutExtension($binary)) init"
}

Install-Release -NoPathUpdate:$NoPathUpdate -Rc:$Rc -Version $Version
