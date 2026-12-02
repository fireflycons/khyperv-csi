# PSScriptAnalyzer settings for the Pester tests.
# As the module settings, plus exclusions for Pester idioms.
@{
    ExcludeRules = @(
        'PSUseSingularNouns',
        'PSUseShouldProcessForStateChangingFunctions',
        'PSAvoidUsingWriteHost',
        # Variables set in BeforeAll/BeforeEach and used in It blocks look unused to the analyzer.
        'PSUseDeclaredVarsMoreThanAssignments',
        # Stubs declare the real cmdlets' parameters only so mocks can bind them.
        'PSReviewUnusedParameter'
    )

    Rules = @{
        PSUseCompatibleSyntax = @{
            Enable         = $true
            TargetVersions = @('5.1', '7.0')
        }
    }
}
