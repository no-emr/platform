# Examples: lab reports

## Example 4.A

**Input (Lab Report Text):**
```
LABORATORY REPORT
Patient: Jane Doe  MRN: 12345
DOB: 03/22/1958  Collection Date: 01/02/2026

COMPREHENSIVE METABOLIC PANEL
Test                    Result    Reference Range    Flag
--------------------------------------------------------------
Glucose, Fasting        156       70-100 mg/dL       HIGH
BUN                     28        7-20 mg/dL         HIGH
Creatinine              1.4       0.6-1.2 mg/dL      HIGH
eGFR                    52        >60 mL/min/1.73m2  LOW
Sodium                  138       136-145 mEq/L
Potassium               4.8       3.5-5.0 mEq/L
Chloride                102       98-106 mEq/L
CO2                     24        22-29 mEq/L
Calcium                 9.2       8.6-10.2 mg/dL
Total Protein           7.1       6.0-8.3 g/dL
Albumin                 3.8       3.5-5.0 g/dL
Bilirubin, Total        0.8       0.1-1.2 mg/dL
Alk Phosphatase         78        44-147 IU/L
AST                     32        10-40 IU/L
ALT                     28        7-56 IU/L

LIPID PANEL
Test                    Result    Reference Range    Flag
--------------------------------------------------------------
Cholesterol, Total      218       <200 mg/dL         HIGH
Triglycerides           195       <150 mg/dL         HIGH
HDL Cholesterol         38        >40 mg/dL          LOW
LDL Cholesterol         141       <100 mg/dL         HIGH
VLDL                    39        5-40 mg/dL

HEMOGLOBIN A1c
HbA1c                   8.2%      <5.7%              HIGH
Estimated Avg Glucose   189       mg/dL

Comments: eGFR indicates Stage 3a CKD. Recommend nephrology referral.
Lipid panel indicates increased cardiovascular risk. Consider intensifying statin therapy.
```

**Output:**
```json
{
  "extraction_id": "lab-2026-01-02-doe-001",
  "source_type": "lab_pdf",
  "extraction_timestamp": "2026-01-02T15:00:00Z",
  "facts": [
    {
      "id": "acn_lab_001",
      "fact_type": "FACT_LAB",
      "raw_name": "Glucose, Fasting: 156 mg/dL",
      "assertion": "present",
      "data": {
        "test_name": "Glucose, Fasting",
        "value": 156,
        "unit": "mg/dL",
        "reference_range": "70-100",
        "interpretation": "high",
        "collection_date": "2026-01-02",
        "panel": "Comprehensive Metabolic Panel"
      },
      "tags": [
        "FACT_LAB",
        "LAB_GLUCOSE_A1C",
        "ORGAN_ENDOCRINE",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_lab_002",
      "fact_type": "FACT_LAB",
      "raw_name": "BUN: 28 mg/dL",
      "assertion": "present",
      "data": {
        "test_name": "BUN",
        "value": 28,
        "unit": "mg/dL",
        "reference_range": "7-20",
        "interpretation": "high",
        "collection_date": "2026-01-02",
        "panel": "Comprehensive Metabolic Panel"
      },
      "tags": [
        "FACT_LAB",
        "LAB_RENAL_FUNCTION",
        "ORGAN_RENAL",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_lab_003",
      "fact_type": "FACT_LAB",
      "raw_name": "Creatinine: 1.4 mg/dL",
      "assertion": "present",
      "data": {
        "test_name": "Creatinine",
        "value": 1.4,
        "unit": "mg/dL",
        "reference_range": "0.6-1.2",
        "interpretation": "high",
        "collection_date": "2026-01-02",
        "panel": "Comprehensive Metabolic Panel"
      },
      "tags": [
        "FACT_LAB",
        "LAB_RENAL_FUNCTION",
        "ORGAN_RENAL",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_lab_004",
      "fact_type": "FACT_LAB",
      "raw_name": "eGFR: 52 mL/min/1.73m2",
      "assertion": "present",
      "data": {
        "test_name": "eGFR",
        "value": 52,
        "unit": "mL/min/1.73m2",
        "reference_range": ">60",
        "interpretation": "low",
        "collection_date": "2026-01-02",
        "panel": "Comprehensive Metabolic Panel",
        "clinical_note": "Stage 3a CKD"
      },
      "tags": [
        "FACT_LAB",
        "LAB_RENAL_FUNCTION",
        "ORGAN_RENAL",
        "COND_CKD_STAGE3",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_lab_005",
      "fact_type": "FACT_LAB",
      "raw_name": "Sodium: 138 mEq/L",
      "assertion": "present",
      "data": {
        "test_name": "Sodium",
        "value": 138,
        "unit": "mEq/L",
        "reference_range": "136-145",
        "interpretation": "normal",
        "collection_date": "2026-01-02",
        "panel": "Comprehensive Metabolic Panel"
      },
      "tags": [
        "FACT_LAB",
        "LAB_ELECTROLYTES",
        "ORGAN_RENAL",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_lab_006",
      "fact_type": "FACT_LAB",
      "raw_name": "Potassium: 4.8 mEq/L",
      "assertion": "present",
      "data": {
        "test_name": "Potassium",
        "value": 4.8,
        "unit": "mEq/L",
        "reference_range": "3.5-5.0",
        "interpretation": "normal",
        "collection_date": "2026-01-02",
        "panel": "Comprehensive Metabolic Panel"
      },
      "tags": [
        "FACT_LAB",
        "LAB_ELECTROLYTES",
        "ORGAN_RENAL",
        "ORGAN_CARDIAC",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_lab_007",
      "fact_type": "FACT_LAB",
      "raw_name": "AST: 32 IU/L",
      "assertion": "present",
      "data": {
        "test_name": "AST",
        "value": 32,
        "unit": "IU/L",
        "reference_range": "10-40",
        "interpretation": "normal",
        "collection_date": "2026-01-02",
        "panel": "Comprehensive Metabolic Panel"
      },
      "tags": [
        "FACT_LAB",
        "LAB_LIVER_FUNCTION",
        "ORGAN_HEPATIC",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_lab_008",
      "fact_type": "FACT_LAB",
      "raw_name": "ALT: 28 IU/L",
      "assertion": "present",
      "data": {
        "test_name": "ALT",
        "value": 28,
        "unit": "IU/L",
        "reference_range": "7-56",
        "interpretation": "normal",
        "collection_date": "2026-01-02",
        "panel": "Comprehensive Metabolic Panel"
      },
      "tags": [
        "FACT_LAB",
        "LAB_LIVER_FUNCTION",
        "ORGAN_HEPATIC",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_lab_009",
      "fact_type": "FACT_LAB",
      "raw_name": "Cholesterol, Total: 218 mg/dL",
      "assertion": "present",
      "data": {
        "test_name": "Total Cholesterol",
        "value": 218,
        "unit": "mg/dL",
        "reference_range": "<200",
        "interpretation": "high",
        "collection_date": "2026-01-02",
        "panel": "Lipid Panel"
      },
      "tags": [
        "FACT_LAB",
        "LAB_LIPIDS",
        "ORGAN_CARDIAC",
        "ORGAN_VASCULAR",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_lab_010",
      "fact_type": "FACT_LAB",
      "raw_name": "LDL Cholesterol: 141 mg/dL",
      "assertion": "present",
      "data": {
        "test_name": "LDL Cholesterol",
        "value": 141,
        "unit": "mg/dL",
        "reference_range": "<100",
        "interpretation": "high",
        "collection_date": "2026-01-02",
        "panel": "Lipid Panel"
      },
      "tags": [
        "FACT_LAB",
        "LAB_LIPIDS",
        "ORGAN_CARDIAC",
        "ORGAN_VASCULAR",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_lab_011",
      "fact_type": "FACT_LAB",
      "raw_name": "HDL Cholesterol: 38 mg/dL",
      "assertion": "present",
      "data": {
        "test_name": "HDL Cholesterol",
        "value": 38,
        "unit": "mg/dL",
        "reference_range": ">40",
        "interpretation": "low",
        "collection_date": "2026-01-02",
        "panel": "Lipid Panel"
      },
      "tags": [
        "FACT_LAB",
        "LAB_LIPIDS",
        "ORGAN_CARDIAC",
        "ORGAN_VASCULAR",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_lab_012",
      "fact_type": "FACT_LAB",
      "raw_name": "Triglycerides: 195 mg/dL",
      "assertion": "present",
      "data": {
        "test_name": "Triglycerides",
        "value": 195,
        "unit": "mg/dL",
        "reference_range": "<150",
        "interpretation": "high",
        "collection_date": "2026-01-02",
        "panel": "Lipid Panel"
      },
      "tags": [
        "FACT_LAB",
        "LAB_LIPIDS",
        "ORGAN_CARDIAC",
        "ORGAN_VASCULAR",
        "ORGAN_ENDOCRINE",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_lab_013",
      "fact_type": "FACT_LAB",
      "raw_name": "HbA1c: 8.2%",
      "assertion": "present",
      "data": {
        "test_name": "HbA1c",
        "value": 8.2,
        "unit": "%",
        "reference_range": "<5.7",
        "interpretation": "high",
        "collection_date": "2026-01-02",
        "estimated_average_glucose": 189
      },
      "tags": [
        "FACT_LAB",
        "LAB_GLUCOSE_A1C",
        "ORGAN_ENDOCRINE",
        "COND_DIABETES",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_cond_001",
      "fact_type": "FACT_CONDITION",
      "raw_name": "eGFR indicates Stage 3a CKD",
      "assertion": "present",
      "status": "active",
      "data": {
        "condition_raw": "Stage 3a CKD",
        "based_on": "eGFR 52",
        "status": "active"
      },
      "tags": [
        "FACT_CONDITION",
        "COND_CKD_STAGE3",
        "ORGAN_RENAL",
        "ASSERT_PRESENT",
        "TEMP_CHRONIC"
      ],
      "confidence": 0.95
    }
  ],
  "text_chunks": [
    {
      "raw_text": "Laboratory findings show elevated fasting glucose (156) and HbA1c (8.2%) indicating poorly controlled diabetes. Renal function is decreased with eGFR of 52 indicating Stage 3a CKD. Lipid panel shows elevated total cholesterol, LDL, and triglycerides with low HDL, indicating increased cardiovascular risk.",
      "tags": [
        "LAB_GLUCOSE_A1C",
        "LAB_RENAL_FUNCTION",
        "LAB_LIPIDS",
        "COND_DIABETES",
        "COND_CKD"
      ],
      "chunk_type": "structured"
    },
    {
      "raw_text": "Clinical recommendations: Nephrology referral recommended for Stage 3a CKD management. Consider intensifying statin therapy given elevated LDL and cardiovascular risk factors.",
      "tags": [
        "COND_CKD",
        "COND_DYSLIPIDEMIA",
        "FACT_INSTRUCTION"
      ],
      "chunk_type": "narrative"
    }
  ],
  "extraction_notes": "Multiple abnormal values identified. Stage 3a CKD diagnosed from eGFR. Diabetes appears poorly controlled. Dyslipidemia with multiple abnormal values. No critical values."
}
```

## Example 3.1: Comprehensive Metabolic Panel

**Raw Input:**
```
LABORATORY REPORT

Patient: Maria Garcia  DOB: 08/15/1958
MRN: 87654321
Collection Date: 01/18/2025 07:30
Report Date: 01/18/2025 14:22

COMPREHENSIVE METABOLIC PANEL (CMP)

Test                    Result      Reference Range    Flag
---------------------------------------------------------------
Glucose, Fasting        156         70-100 mg/dL       HIGH
BUN                     32          7-20 mg/dL         HIGH
Creatinine              2.1         0.6-1.2 mg/dL      HIGH
eGFR                    24          >60 mL/min         LOW
Sodium                  138         136-145 mEq/L      
Potassium               5.8         3.5-5.0 mEq/L      HIGH
Chloride                104         98-106 mEq/L       
CO2                     18          22-29 mEq/L        LOW
Calcium                 8.2         8.6-10.2 mg/dL     LOW
Total Protein           6.8         6.0-8.3 g/dL       
Albumin                 3.2         3.5-5.0 g/dL       LOW
Bilirubin, Total        0.8         0.1-1.2 mg/dL      
Alkaline Phosphatase    95          44-147 U/L         
AST                     28          10-40 U/L          
ALT                     35          7-56 U/L           

HEMOGLOBIN A1C
HbA1c                   8.9%        <5.7%              HIGH

Comments: 
- eGFR indicates Stage 4 CKD
- Elevated potassium - recommend recheck and dietary counseling
- Poor glycemic control - consider therapy adjustment
```

**Expected Extraction:**
```json
{
  "facts": [
    {
      "id": "acn_lab_001",
      "fact_type": "FACT_LAB",
      "raw_name": "Glucose, Fasting: 156 mg/dL (HIGH)",
      "assertion": "present",
      "data": {
        "test_name": "Fasting Glucose",
        "value": 156,
        "unit": "mg/dL",
        "reference_range": "70-100 mg/dL",
        "interpretation": "high"
      },
      "tags": [
        "FACT_LAB",
        "LAB_GLUCOSE_A1C",
        "ORGAN_ENDOCRINE",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_lab_002",
      "fact_type": "FACT_LAB",
      "raw_name": "BUN: 32 mg/dL (HIGH)",
      "assertion": "present",
      "data": {
        "test_name": "BUN",
        "value": 32,
        "unit": "mg/dL",
        "reference_range": "7-20 mg/dL",
        "interpretation": "high"
      },
      "tags": [
        "FACT_LAB",
        "LAB_RENAL_FUNCTION",
        "ORGAN_RENAL",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_lab_003",
      "fact_type": "FACT_LAB",
      "raw_name": "Creatinine: 2.1 mg/dL (HIGH)",
      "assertion": "present",
      "data": {
        "test_name": "Creatinine",
        "value": 2.1,
        "unit": "mg/dL",
        "reference_range": "0.6-1.2 mg/dL",
        "interpretation": "high"
      },
      "tags": [
        "FACT_LAB",
        "LAB_RENAL_FUNCTION",
        "ORGAN_RENAL",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_lab_004",
      "fact_type": "FACT_LAB",
      "raw_name": "eGFR: 24 mL/min (LOW)",
      "assertion": "present",
      "data": {
        "test_name": "eGFR",
        "value": 24,
        "unit": "mL/min",
        "reference_range": ">60 mL/min",
        "interpretation": "severely decreased",
        "ckd_stage": "Stage 4"
      },
      "tags": [
        "FACT_LAB",
        "LAB_RENAL_FUNCTION",
        "ORGAN_RENAL",
        "TEMP_CURRENT",
        "SEV_SEVERE"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_lab_005",
      "fact_type": "FACT_LAB",
      "raw_name": "Potassium: 5.8 mEq/L (HIGH)",
      "assertion": "present",
      "data": {
        "test_name": "Potassium",
        "value": 5.8,
        "unit": "mEq/L",
        "reference_range": "3.5-5.0 mEq/L",
        "interpretation": "high",
        "clinical_significance": "hyperkalemia - recommend recheck"
      },
      "tags": [
        "FACT_LAB",
        "LAB_ELECTROLYTES",
        "ORGAN_RENAL",
        "ORGAN_CARDIAC",
        "TEMP_CURRENT",
        "SEV_MODERATE"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_lab_006",
      "fact_type": "FACT_LAB",
      "raw_name": "CO2: 18 mEq/L (LOW)",
      "assertion": "present",
      "data": {
        "test_name": "CO2 (Bicarbonate)",
        "value": 18,
        "unit": "mEq/L",
        "reference_range": "22-29 mEq/L",
        "interpretation": "low",
        "clinical_significance": "metabolic acidosis likely"
      },
      "tags": [
        "FACT_LAB",
        "LAB_ELECTROLYTES",
        "ORGAN_RENAL",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_lab_007",
      "fact_type": "FACT_LAB",
      "raw_name": "Calcium: 8.2 mg/dL (LOW)",
      "assertion": "present",
      "data": {
        "test_name": "Calcium",
        "value": 8.2,
        "unit": "mg/dL",
        "reference_range": "8.6-10.2 mg/dL",
        "interpretation": "low"
      },
      "tags": [
        "FACT_LAB",
        "LAB_ELECTROLYTES",
        "ORGAN_RENAL",
        "ORGAN_MSK",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_lab_008",
      "fact_type": "FACT_LAB",
      "raw_name": "Albumin: 3.2 g/dL (LOW)",
      "assertion": "present",
      "data": {
        "test_name": "Albumin",
        "value": 3.2,
        "unit": "g/dL",
        "reference_range": "3.5-5.0 g/dL",
        "interpretation": "low"
      },
      "tags": [
        "FACT_LAB",
        "LAB_LIVER_FUNCTION",
        "LAB_NUTRITIONAL",
        "ORGAN_HEPATIC",
        "ORGAN_RENAL",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_lab_009",
      "fact_type": "FACT_LAB",
      "raw_name": "HbA1c: 8.9% (HIGH)",
      "assertion": "present",
      "data": {
        "test_name": "HbA1c",
        "value": 8.9,
        "unit": "%",
        "reference_range": "<5.7%",
        "interpretation": "high",
        "diabetes_control": "poor"
      },
      "tags": [
        "FACT_LAB",
        "LAB_GLUCOSE_A1C",
        "ORGAN_ENDOCRINE",
        "TEMP_CURRENT"
      ],
      "confidence": 0.99
    },
    {
      "id": "acn_cond_001",
      "fact_type": "FACT_CONDITION",
      "raw_name": "Stage 4 CKD (inferred from eGFR 24)",
      "assertion": "present",
      "status": "active",
      "data": {
        "condition_raw": "Chronic Kidney Disease Stage 4",
        "evidence": "eGFR 24 mL/min",
        "status": "active"
      },
      "tags": [
        "FACT_CONDITION",
        "COND_CKD",
        "COND_CKD_STAGE4",
        "ORGAN_RENAL",
        "ASSERT_PRESENT",
        "TEMP_CHRONIC",
        "SEV_SEVERE"
      ],
      "confidence": 0.95
    }
  ]
}
```
