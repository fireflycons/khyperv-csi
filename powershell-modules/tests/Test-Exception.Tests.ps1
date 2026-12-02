BeforeAll {
    . (Join-Path (Join-Path $PSScriptRoot 'TestHelpers') 'TestSetup.ps1')
}

Describe 'Test-PVException' {

    It 'throws "<Code> : message" so the Go runner can parse the code' -TestCases @(
        @{ Code = 'NOT_FOUND' }
        @{ Code = 'INVALID_ARGUMENT' }
        @{ Code = 'FAILED_PRECONDITION' }
        @{ Code = 'RESOURCE_EXHAUSTED' }
    ) {
        { Test-PVException -CanonicalCsiError $Code } | Should -Throw -ExpectedMessage "$Code : *"
    }
}
